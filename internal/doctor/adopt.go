package doctor

import (
	"fmt"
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
		switch c.it.Kind {
		case library.KindPermission, library.KindHook, library.KindMCP:
			continue
		}
		if c.it.Source == "" || external(c.it.Source) {
			continue
		}
		units, err := d.ownExport(c)
		if err != nil {
			return adoption{}, err
		}
		if handWritten(c.it) {
			if !slices.ContainsFunc(units, func(u plan.Unit) bool { return u.Path == c.it.Source }) {
				c.keepsOriginal()
			}
			continue
		}
		var elsewhere, same []string
		for _, u := range units {
			switch {
			case u.Kind == manifest.UnitFile && (u.Path == c.it.Source || strings.HasPrefix(u.Path, c.it.Source+string(filepath.Separator))):
				same = append(same, u.Path)
			case !external(u.Path):
				elsewhere = append(elsewhere, u.Path)
			}
		}
		for _, path := range same {
			if entry, err := fsx.Inspect(path); err == nil && entry.Exists && !external(path) && !slices.Contains(a.adopt, path) {
				a.adopt = append(a.adopt, path)
			}
		}
		if len(same) == 0 && len(elsewhere) > 0 {
			c.keepsOriginal()
		}
	}
	slices.Sort(a.adopt)
	return a, nil
}

func (d *doctor) ownExport(c *candidate) ([]plan.Unit, error) {
	ad, ok := d.adapter(c.tool)
	if !ok {
		return nil, fmt.Errorf("unknown tool %q", c.tool)
	}
	t := c.target
	t.Selected = []string{c.tool}
	units, _, err := ad.Export(t, []library.Item{c.it})
	if err != nil {
		return nil, fmt.Errorf("export %s %q: %w", c.it.Kind, c.it.Name, err)
	}
	return units, nil
}

func (c *candidate) keepsOriginal() {
	if !slices.Contains(c.it.Targets.Exclude, c.tool) {
		c.it.Targets.Exclude = append(c.it.Targets.Exclude, c.tool)
		slices.Sort(c.it.Targets.Exclude)
	}
}
