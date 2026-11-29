package doctor

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

const rulesDirName = "rules"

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
			c.keepsOriginalFor(c.tool)
			continue
		}
		if handWritten(c.it) {
			continue
		}
		for _, path := range sameFiles(units, c.it.Source) {
			if entry, err := fsx.Inspect(path); err == nil && entry.Exists && !external(path) && !slices.Contains(a.adopt, path) {
				a.adopt = append(a.adopt, path)
			}
		}
	}
	slices.Sort(a.adopt)
	return a, nil
}

func (d *doctor) keepHolderOriginals(ch *choice, external func(string) bool) error {
	c := ch.cand
	for _, tool := range slices.Sorted(maps.Keys(ch.versions)) {
		held := ch.versions[tool]
		if tool == c.tool || held.Source == "" || external(held.Source) {
			continue
		}
		units, _, err := d.exportFor(c, tool)
		if err != nil {
			return err
		}
		if loadsElsewhere(held, units, external) {
			c.keepsOriginalFor(tool)
		}
	}
	return nil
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

func sameFiles(units []plan.Unit, source string) []string {
	var same []string
	for _, u := range units {
		if u.Kind == manifest.UnitFile && (u.Path == source || strings.HasPrefix(u.Path, source+string(filepath.Separator))) {
			same = append(same, u.Path)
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

func (c *candidate) keepsOriginalFor(tool string) {
	if !slices.Contains(c.it.Targets.Exclude, tool) {
		c.it.Targets.Exclude = append(c.it.Targets.Exclude, tool)
		slices.Sort(c.it.Targets.Exclude)
	}
}
