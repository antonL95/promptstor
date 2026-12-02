package plan

import (
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/library"
)

const ReasonExternal = "managed externally: "

func (c FileChange) Carries(ids map[library.ID]bool) bool {
	for _, u := range c.Units {
		if slices.ContainsFunc(u.Items, func(id library.ID) bool { return ids[id] }) {
			return true
		}
	}
	return false
}

func (c FileChange) Informational() bool {
	return strings.HasPrefix(c.Blocked, ReasonSymlinked) || strings.HasPrefix(c.Blocked, ReasonExternal)
}

func ExternalFor(external []string, path string) (string, bool) {
	return fsx.Within(external, path)
}

func External(external []string, path string) bool {
	_, found := fsx.Within(external, path)
	return found
}
