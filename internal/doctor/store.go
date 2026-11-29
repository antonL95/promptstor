package doctor

import (
	"fmt"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
)

func scopeLayer(scope adapter.Scope) library.Layer {
	if scope == adapter.ScopeProject {
		return library.LayerProject
	}
	return library.LayerPersonal
}

func (d *doctor) storeLibrary(cands []*candidate) error {
	existing := map[string]library.ID{}
	used := map[string]bool{}
	loaded := map[string]bool{}
	if !d.opt.DryRun {
		if _, _, err := d.e.WriteMissingIDs(d.opt.Project); err != nil {
			return err
		}
	}
	for _, c := range keptCandidates(cands) {
		layer := scopeLayer(c.target.Scope)
		dir, err := d.layerDir(layer)
		if err != nil {
			return err
		}
		if !loaded[dir] {
			loaded[dir] = true
			items, err := library.LoadLayer(dir, layer, library.LoadOptions{AssignTemporaryIDs: true})
			if err != nil {
				return err
			}
			for _, it := range items {
				if path, err := library.ItemPath(dir, it); err == nil {
					existing[path] = it.ID
				}
			}
		}
		path, err := library.ItemPath(dir, c.it)
		if err != nil {
			d.w.printf("not pulled: %v\n", err)
			c.drop = true
			continue
		}
		if used[path] {
			d.w.printf("not pulled: %s %q has the same file name as another pulled item\n", c.it.Kind, c.it.Name)
			c.drop = true
			continue
		}
		used[path] = true
		if id, found := existing[path]; found {
			c.it.ID = id
		}
		c.it.Layer = layer
		if d.opt.DryRun {
			c.stored = true
			continue
		}
		if _, err := library.WriteItem(dir, c.it); err != nil {
			d.w.printf("not pulled: %v\n", err)
			c.drop = true
			continue
		}
		c.stored = true
	}
	return nil
}

func (d *doctor) unstorable(cands []*candidate) ([]string, error) {
	used := map[string]string{}
	var notes []string
	for _, c := range keptCandidates(cands) {
		dir, err := d.layerDir(scopeLayer(c.target.Scope))
		if err != nil {
			return nil, err
		}
		path, err := library.ItemPath(dir, c.it)
		switch {
		case err != nil:
			c.drop = true
			notes = append(notes, fmt.Sprintf("%s (%v)", c.it.Name, err))
		case used[path] != "":
			c.drop = true
			notes = append(notes, fmt.Sprintf("%s (same file name as %s)", c.it.Name, used[path]))
		default:
			used[path] = c.it.Name
		}
	}
	return notes, nil
}

func storedItems(cands []*candidate) []library.Item {
	var items []library.Item
	for _, c := range cands {
		if c.kept() && c.stored {
			items = append(items, c.it)
		}
	}
	return items
}
