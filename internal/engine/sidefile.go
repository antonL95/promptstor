package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

const (
	reasonSectionLeft = "PromptStor's section is still in %s (%s); remove it there, then run promptstor sync to use %s"
	stateSymlinked    = "now symlinked"
	stateExternal     = "now managed externally"
)

func (x *toolExport) withholdSideFiles(t adapter.Target, units []plan.Unit, m manifest.Manifest) []plan.Unit {
	left := map[string]bool{}
	for _, u := range units {
		if _, seen := left[u.StandsIn]; u.StandsIn != "" && !seen {
			left[u.StandsIn] = sectionLeft(m, x.tool, u.StandsIn)
		}
	}
	reported := map[library.ID]bool{}
	return slices.DeleteFunc(units, func(u plan.Unit) bool {
		if u.StandsIn == "" || !left[u.StandsIn] {
			return false
		}
		if u.Kind != manifest.UnitFile {
			return true
		}
		state := stateSymlinked
		if plan.External(t.External, u.StandsIn) {
			state = stateExternal
		}
		reason := fmt.Sprintf(reasonSectionLeft, adapter.HomePath(t.Env, u.StandsIn), state, adapter.HomePath(t.Env, u.Path))
		for _, id := range u.Items {
			if !reported[id] {
				reported[id] = true
				x.report(adapter.Unsupported{ItemID: id, Name: x.originals[id].Name, Tool: x.tool, Reason: reason})
			}
		}
		return true
	})
}

func sectionLeft(m manifest.Manifest, tool, path string) bool {
	owned := slices.ContainsFunc(m.ForTool(tool), func(e manifest.Entry) bool {
		return e.Path == path && e.Unit == manifest.UnitSection && !e.Adopted
	})
	if !owned {
		return false
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		return true
	}
	_, found, err := plan.ExtractUnit(manifest.UnitSection, data, "", true)
	return found || err != nil
}
