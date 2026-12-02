package drift

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

const (
	detailLeftBehind = "PromptStor's part of this file is still there, but the file is %s; remove it there by hand"
	stateSymlinked   = "now symlinked"
	stateExternal    = "now managed externally"
)

func (c checker) leftBehind(e manifest.Entry) (string, error) {
	state := stateExternal
	if !plan.External(c.e.Config.External, e.Path) {
		_, linked, err := fsx.LinkedAncestor(e.Root, e.Path)
		if err != nil || !linked {
			return "", nil
		}
		state = stateSymlinked
	}
	data, err := os.ReadFile(e.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("check %s: %w", e.Path, err)
	}
	if _, found, err := plan.ExtractUnit(e.Unit, data, e.Key, true); err != nil || !found {
		return "", nil
	}
	return fmt.Sprintf(detailLeftBehind, state), nil
}
