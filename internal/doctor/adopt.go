package doctor

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/managed"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

const rulesDirName = "rules"

const (
	keptOwnFile   = "own file"
	keptImported  = "imported"
	keptLinked    = "linked"
	keptIdentical = "identical"
)

type adoption struct {
	adopt []string
}

func handWritten(it library.Item) bool {
	return it.Kind == library.KindRule && it.Source != "" && filepath.Base(filepath.Dir(it.Source)) != rulesDirName
}

func scopeRoot(t adapter.Target) string {
	if t.Scope == adapter.ScopeProject {
		return t.ProjectRoot
	}
	return t.Env.Home
}

func (d *doctor) collectFiles(cands []*candidate, external func(string) bool) (adoption, error) {
	var a adoption
	for _, c := range keptCandidates(cands) {
		if !adoptable(c.it.Kind) || c.it.Source == "" || external(c.it.Source) {
			continue
		}
		units, _, err := d.exportFor(c, c.tool)
		if err != nil {
			return adoption{}, err
		}
		if loadsElsewhere(c.it, units, external) {
			c.keepsOriginalFor(c.tool, originReason(c.it))
			continue
		}
		if handWritten(c.it) {
			continue
		}
		for _, u := range sameFiles(units, c.it.Source) {
			if entry, err := fsx.Inspect(u.Path); err == nil && entry.Exists && !external(u.Path) && !slices.Contains(a.adopt, u.Path) {
				a.adopt = append(a.adopt, u.Path)
			}
		}
	}
	slices.Sort(a.adopt)
	return a, nil
}

func (d *doctor) settleCopies(s *firstRunState, ch *choice) ([]string, error) {
	c := ch.cand
	var links []string
	for _, tool := range s.selected {
		if !d.supports(tool, c.it.Kind) {
			continue
		}
		units, _, err := d.exportFor(c, tool)
		if err != nil {
			return nil, err
		}
		linked, err := linkedCopies(units)
		if err != nil {
			return nil, err
		}
		if len(linked) > 0 {
			c.keepsOriginalFor(tool, keptLinked)
			links = append(links, linked...)
			continue
		}
		held, holds := ch.versions[tool]
		if !holds || held.Source == "" || held.Source == c.it.Source || s.isExternal(held.Source) {
			continue
		}
		if loadsElsewhere(held, units, s.isExternal) {
			c.keepsOriginalFor(tool, copyReason(held, c.it))
			continue
		}
		foreign, err := foreignFiles(sameFiles(units, held.Source))
		if err != nil {
			return nil, err
		}
		switch {
		case len(foreign) == 0:
		case !onlyItemAt(s, tool, held):
			c.keepsOriginalFor(tool, copyReason(held, c.it))
		default:
			ch.replaces = append(ch.replaces, foreign...)
		}
	}
	return links, nil
}

func linkedCopies(units []plan.Unit) ([]string, error) {
	var links []string
	for _, u := range units {
		if u.Kind != manifest.UnitFile {
			continue
		}
		link, linked, err := fsx.LinkedAncestor(u.Root, u.Path)
		if err != nil {
			return nil, fmt.Errorf("check %s: %w", u.Path, err)
		}
		if !linked {
			continue
		}
		if _, err := os.Lstat(u.Path); err == nil {
			links = append(links, link)
		}
	}
	return links, nil
}

func foreignFiles(units []plan.Unit) ([]plan.SnapshotEntry, error) {
	var foreign []plan.SnapshotEntry
	for _, u := range units {
		entry, err := fsx.Inspect(u.Path)
		if err != nil {
			return nil, fmt.Errorf("check %s: %w", u.Path, err)
		}
		if !entry.Exists || !entry.Mode.IsRegular() {
			continue
		}
		current, err := os.ReadFile(u.Path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", u.Path, err)
		}
		if !bytes.Equal(current, u.Content) && !bytes.Contains(current, []byte(managed.Notice)) {
			foreign = append(foreign, plan.SnapshotEntry{Tool: u.Tool, Path: u.Path, Root: u.Root})
		}
	}
	return foreign, nil
}

func onlyItemAt(s *firstRunState, tool string, held library.Item) bool {
	for _, scope := range s.scopes {
		if slices.ContainsFunc(scope.byTool[tool].Items, func(it library.Item) bool { return it.Source == held.Source && !sameItem(it, held) }) {
			return false
		}
	}
	return true
}

func adoptable(kind library.Kind) bool {
	switch kind {
	case library.KindPermission, library.KindHook, library.KindMCP:
		return false
	}
	return true
}

func loadsElsewhere(held library.Item, units []plan.Unit, external func(string) bool) bool {
	if handWritten(held) {
		return !slices.ContainsFunc(units, func(u plan.Unit) bool { return u.Path == held.Source })
	}
	if len(sameFiles(units, held.Source)) > 0 {
		return false
	}
	return slices.ContainsFunc(units, func(u plan.Unit) bool { return !external(u.Path) })
}

func sameFiles(units []plan.Unit, source string) []plan.Unit {
	var same []plan.Unit
	for _, u := range units {
		if u.Kind == manifest.UnitFile && (u.Path == source || strings.HasPrefix(u.Path, source+string(filepath.Separator))) {
			same = append(same, u)
		}
	}
	return same
}

func (d *doctor) exportFor(c *candidate, tool string) ([]plan.Unit, []adapter.Unsupported, error) {
	ad, ok := d.adapter(tool)
	if !ok {
		return nil, nil, fmt.Errorf("unknown tool %q", tool)
	}
	t := c.target
	t.Selected = []string{tool}
	units, unsupported, err := ad.Export(t, []library.Item{c.it})
	if err != nil {
		return nil, nil, fmt.Errorf("export %s %q for %s: %w", c.it.Kind, c.it.Name, tool, err)
	}
	return units, unsupported, nil
}

func originReason(held library.Item) string {
	if handWritten(held) {
		return keptImported
	}
	return keptOwnFile
}

func copyReason(held, chosen library.Item) string {
	if sameContent(held, chosen) {
		return keptIdentical
	}
	return originReason(held)
}

func (c *candidate) keepsOriginalFor(tool, reason string) {
	if c.originals == nil {
		c.originals = map[string]string{}
	}
	if c.originals[tool] == "" {
		c.originals[tool] = reason
	}
	if !slices.Contains(c.it.Targets.Exclude, tool) {
		c.it.Targets.Exclude = append(c.it.Targets.Exclude, tool)
		slices.Sort(c.it.Targets.Exclude)
	}
}
