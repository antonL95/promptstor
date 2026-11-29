package doctor

import (
	"bytes"
	"cmp"
	"maps"
	"reflect"
	"slices"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
)

type Group int

const (
	GroupShared Group = iota
	GroupKept
	GroupDifferent
	GroupLeftAlone
)

type choice struct {
	cand        *candidate
	group       Group
	reach       []string
	unsupported []string
	versions    map[string]library.Item
	winner      string
	replaces    []plan.SnapshotEntry
	kept        map[string]string
}

type firstRunChoices struct {
	primary             string
	tools               []string
	items               []*choice
	leftAlone           int
	guards, registerMCP bool
}

func (d *doctor) decide(s *firstRunState) (*firstRunChoices, error) {
	s.cands = d.pull(s.scopes, ranked(s.selected, s.primary, s.counts), s.selected)
	a, err := d.collectFiles(s.cands, s.isExternal)
	if err != nil {
		return nil, err
	}
	s.adoption = a
	c := &firstRunChoices{primary: s.primary, tools: s.selected, guards: true, registerMCP: true}
	var links []string
	for _, cand := range keptCandidates(s.cands) {
		ch := classify(s, cand)
		if adoptable(cand.it.Kind) {
			linked, err := d.settleCopies(s, ch)
			if err != nil {
				return nil, err
			}
			links = append(links, linked...)
		}
		ch.kept = maps.Clone(cand.originals)
		if err := d.reach(ch, s.selected); err != nil {
			return nil, err
		}
		c.items = append(c.items, ch)
	}
	s.adoption.adopt = union(s.adoption.adopt, d.replacements(c))
	c.leftAlone = leftAlone(s, links)
	return c, nil
}

func classify(s *firstRunState, cand *candidate) *choice {
	ch := &choice{cand: cand, winner: cand.tool, versions: map[string]library.Item{}}
	switch {
	case perTool(cand.it.Kind):
		ch.group = GroupKept
		ch.holdAll(cand.it.Targets.Include)
	case cand.it.Kind == library.KindPermission:
		ch.group = GroupKept
		ch.holdAll(cand.sources)
		if p := cand.it.Portable; p != nil && len(p.AllowMCPServers) == 0 {
			ch.group = GroupShared
		}
	default:
		ch.group = GroupShared
		for tool, it := range copiesOf(s, cand) {
			ch.versions[tool] = it
			if !sameContent(it, cand.it) {
				ch.group = GroupDifferent
			}
		}
	}
	return ch
}

func (ch *choice) holdAll(tools []string) {
	for _, tool := range tools {
		ch.versions[tool] = ch.cand.it
	}
}

func copiesOf(s *firstRunState, cand *candidate) map[string]library.Item {
	copies := map[string]library.Item{cand.tool: cand.it}
	for _, scope := range s.scopes {
		if scope.target.Scope != cand.target.Scope || scope.target.ProjectRoot != cand.target.ProjectRoot {
			continue
		}
		for _, tool := range s.selected {
			if _, found := copies[tool]; found {
				continue
			}
			for _, it := range scope.byTool[tool].Items {
				if it, ok := pullable(it, tool); ok && sameItem(it, cand.it) {
					copies[tool] = it
					break
				}
			}
		}
	}
	return copies
}

func sameItem(a, b library.Item) bool {
	if a.Kind != b.Kind {
		return false
	}
	return normalName(a.Name) == normalName(b.Name) || (a.Kind == library.KindRule && ruleText(a) == ruleText(b))
}

func sameContent(a, b library.Item) bool {
	if a.Description != b.Description || !sameFrontmatter(a, b) {
		return false
	}
	if a.Kind == library.KindRule {
		return ruleText(a) == ruleText(b)
	}
	return a.Body == b.Body && maps.EqualFunc(a.Files, b.Files, func(x, y library.File) bool { return bytes.Equal(x.Data, y.Data) })
}

func sameFrontmatter(a, b library.Item) bool {
	return cmp.Or(a.Activation, library.ActivationAlways) == cmp.Or(b.Activation, library.ActivationAlways) &&
		slices.Equal(a.Scope, b.Scope) &&
		maps.EqualFunc(a.Meta, b.Meta, reflect.DeepEqual) &&
		maps.EqualFunc(a.Native, b.Native, reflect.DeepEqual)
}

func (d *doctor) reach(ch *choice, selected []string) error {
	if ch.group == GroupKept {
		ch.reach = slices.Sorted(maps.Keys(ch.versions))
		return nil
	}
	for _, tool := range selected {
		if !d.supports(tool, ch.cand.it.Kind) {
			continue
		}
		units, unsupported, err := d.exportFor(ch.cand, tool)
		if err != nil {
			return err
		}
		if len(units) == 0 && slices.ContainsFunc(unsupported, func(u adapter.Unsupported) bool { return !adapter.Provided(u) }) {
			ch.unsupported = append(ch.unsupported, tool)
			continue
		}
		ch.reach = append(ch.reach, tool)
	}
	return nil
}

func (c *firstRunChoices) apply() {
	for _, ch := range c.items {
		it := &ch.cand.it
		switch {
		case ch.group == GroupKept:
			it.Targets.Include = slices.Clone(ch.reach)
		case it.Kind == library.KindPermission:
			it.Targets.Include = slices.Sorted(slices.Values(slices.Concat(ch.reach, ch.unsupported)))
		default:
			it.Targets.Include = nil
		}
	}
}

func leftAlone(s *firstRunState, links []string) int {
	paths := map[string]bool{}
	for _, scope := range s.scopes {
		root := scopeRoot(scope.target)
		for _, tool := range s.selected {
			for _, it := range scope.byTool[tool].Items {
				if it.Source == "" || paths[it.Source] {
					continue
				}
				if _, linked, err := fsx.LinkedAncestor(root, it.Source); s.isExternal(it.Source) || (err == nil && linked) {
					paths[it.Source] = true
				}
			}
		}
	}
	for _, link := range links {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(paths)), func(counted string) bool {
			_, within := fsx.Within([]string{link}, counted)
			return within
		}) {
			paths[link] = true
		}
	}
	return len(paths)
}
