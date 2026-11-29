package adapter

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/plan"
)

const (
	SideFileName        = "promptstor.md"
	reasonLinkedFolder  = "%s is symlinked, and PromptStor never writes through a symlink"
	reasonExternalSide  = "%s is managed externally, and PromptStor never writes there"
	reasonAddLineFormat = "add %q to %s"
)

func RulesElsewhere(t Target, root, path string) bool {
	if plan.External(t.External, path) {
		return true
	}
	link, linked, err := fsx.LinkedAncestor(root, path)
	if err != nil || !linked {
		return false
	}
	return link != path || !slices.Contains(t.ReplaceSymlinks, path)
}

func Unwritable(t Target, root, path string) (string, bool) {
	if ext, found := plan.ExternalFor(t.External, path); found {
		return ext, true
	}
	link, linked, err := fsx.LinkedAncestor(root, path)
	if err != nil {
		return path, true
	}
	return link, linked
}

func SideFileBlocked(t Target, root, path string) string {
	blocker, blocked := Unwritable(t, root, path)
	if !blocked {
		return ""
	}
	if plan.External(t.External, path) {
		return fmt.Sprintf(reasonExternalSide, HomePath(t.Env, blocker))
	}
	return fmt.Sprintf(reasonLinkedFolder, HomePath(t.Env, blocker))
}

func AddLine(line, file string) string {
	return fmt.Sprintf(reasonAddLineFormat, line, file)
}

func HomePath(env paths.Env, path string) string {
	relative, err := filepath.Rel(env.Home, path)
	if err != nil || !filepath.IsLocal(relative) {
		return path
	}
	return "~/" + strings.ReplaceAll(relative, string(filepath.Separator), "/")
}
