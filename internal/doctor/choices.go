package doctor

import (
	"bytes"
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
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
	key         string
	group       Group
	reach       []string
	unsupported []string
	partly      []string
	versions    map[string]library.Item
	winner      string
	reviewed    bool
	replaces    []plan.SnapshotEntry
	kept        map[string]string
}

type firstRunChoices struct {
	primary             string
	tools               []string
	items               []*choice
	leftAlone           int
	moved               int
	notPulled           []string
	guards, registerMCP bool
	home                string
	blocked             []blockedFile
	problems            []drift.Finding
}

func (d *doctor) decide(s *firstRunState) (*firstRunChoices, error) {
	s.cands = d.pull(s.scopes, ranked(s.selected, s.primary, s.counts), s.selected)
	c := &firstRunChoices{primary: s.primary, tools: s.selected, guards: true, registerMCP: true}
	notPulled, err := d.unstorable(s.cands)
	if err != nil {
		return nil, err
	}
	c.notPulled = notPulled
	for _, cand := range keptCandidates(s.cands) {
		ch := classify(s, cand)
		s.override(ch)
		c.items = append(c.items, ch)
	}
	shareOneVersion(c.items)
	keepSiblingVersions(c.items)
	adopted, err := d.collectFiles(s.cands)
	if err != nil {
		return nil, err
	}
	for _, ch := range c.items {
		if adoptable(ch.cand.it.Kind) {
			if err := d.settleCopies(s, ch); err != nil {
				return nil, err
			}
		}
		ch.kept = maps.Clone(ch.cand.originals)
		if err := d.reach(ch, s.selected); err != nil {
			return nil, err
		}
	}
	s.adopted = union(adopted, d.replacements(c))
	c.leftAlone = leftAlone(s, c)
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
	ch.key = choiceKey(cand)
	return ch
}

func choiceKey(cand *candidate) string {
	parts := []string{string(cand.target.Scope), cand.target.ProjectRoot, string(cand.it.Kind), normalName(cand.it.Name)}
	if perTool(cand.it.Kind) {
		parts = append(parts, cand.it.Targets.Include...)
	}
	return strings.Join(parts, "\x00")
}

func (ch *choice) holdAll(tools []string) {
	for _, tool := range tools {
		ch.versions[tool] = ch.cand.it
	}
}

func (s *firstRunState) override(ch *choice) {
	if winner, found := s.winners[ch.key]; found && ch.group == GroupDifferent {
		ch.switchTo(winner)
		ch.reviewed = true
	}
	if share, found := s.share[ch.key]; found && changeable(ch) && share != ch.shared() {
		ch.setShared(share)
	}
}

func (ch *choice) shared() bool { return ch.group != GroupKept }

func (ch *choice) switchTo(tool string) {
	it, found := ch.versions[tool]
	if !found || tool == ch.winner {
		return
	}
	it.ID = ch.cand.it.ID
	it.Targets = library.Targets{}
	ch.cand.it = it
	ch.cand.tool = tool
	ch.winner = tool
}

func (ch *choice) setShared(share bool) {
	if share {
		ch.group = GroupShared
		return
	}
	if ch.group == GroupDifferent {
		for _, tool := range slices.Sorted(maps.Keys(ch.versions)) {
			if tool != ch.winner {
				ch.cand.keepsOriginalFor(tool, keptOwnFile)
				delete(ch.versions, tool)
			}
		}
	}
	ch.group = GroupKept
}

func versionName(ch *choice) string {
	return string(ch.cand.it.Kind) + "\x00" + normalName(ch.cand.it.Name)
}

func shareOneVersion(items []*choice) {
	shared := map[string]bool{}
	for _, ch := range items {
		if !perTool(ch.cand.it.Kind) || !ch.shared() {
			continue
		}
		if shared[versionName(ch)] {
			ch.setShared(false)
			continue
		}
		shared[versionName(ch)] = true
	}
}

func keepSiblingVersions(items []*choice) {
	for _, ch := range items {
		if !perTool(ch.cand.it.Kind) || ch.group == GroupKept {
			continue
		}
		for _, other := range items {
			if other != ch && other.group == GroupKept && other.cand.it.Kind == ch.cand.it.Kind && normalName(other.cand.it.Name) == normalName(ch.cand.it.Name) {
				for _, tool := range other.cand.it.Targets.Include {
					ch.cand.keepsOriginalFor(tool, keptOwnFile)
				}
			}
		}
	}
}

func (ch *choice) copyTools(selected []string) []string {
	if ch.group == GroupKept {
		return slices.Sorted(maps.Keys(ch.versions))
	}
	return selected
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
			ch.unsupported = append(ch.unsupported, tool)
			continue
		}
		units, unsupported, err := d.exportFor(ch.cand, tool)
		if err != nil {
			return err
		}
		missing := slices.ContainsFunc(unsupported, func(u adapter.Unsupported) bool { return !adapter.Provided(u) })
		some, all := d.denyCoverage(ch.cand.it, tool)
		if (len(units) == 0 && missing) || !some {
			ch.unsupported = append(ch.unsupported, tool)
			continue
		}
		ch.reach = append(ch.reach, tool)
		if missing || !all {
			ch.partly = append(ch.partly, tool)
		}
	}
	return nil
}

func (d *doctor) denyCoverage(it library.Item, tool string) (some, all bool) {
	p := it.Portable
	if it.Kind != library.KindPermission || p == nil {
		return true, true
	}
	a, found := d.adapter(tool)
	if !found {
		return false, false
	}
	caps := a.Capabilities().Portable
	wanted := []struct {
		entries     int
		expressible bool
	}{
		{len(p.DenyCommands), caps.DenyCommands},
		{len(p.DenyPaths), caps.DenyPaths},
		{len(p.AllowMCPServers), caps.AllowMCPServers},
	}
	some, all, held := false, true, false
	for _, w := range wanted {
		if w.entries == 0 {
			continue
		}
		held = true
		some = some || w.expressible
		all = all && w.expressible
	}
	return some || !held, all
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

func leftAlone(s *firstRunState, c *firstRunChoices) int {
	counted := map[string]bool{}
	count := func(tool string, it library.Item) {
		counted[strings.Join([]string{tool, string(it.Kind), normalName(it.Name)}, "\x00")] = true
	}
	for _, scope := range s.scopes {
		root := scopeRoot(scope.target)
		for _, tool := range s.selected {
			for _, it := range scope.byTool[tool].Items {
				if it.Source == "" || titleOnlyRule(it) {
					continue
				}
				if _, linked, err := fsx.LinkedAncestor(root, it.Source); err == nil && linked {
					count(tool, it)
				}
			}
		}
	}
	for _, ch := range c.items {
		for tool, reason := range ch.kept {
			if reason != keptLinked {
				continue
			}
			held, found := ch.versions[tool]
			if !found {
				held = ch.cand.it
			}
			count(tool, held)
		}
	}
	return len(counted)
}
