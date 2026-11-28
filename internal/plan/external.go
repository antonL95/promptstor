package plan

import (
	"strings"

	"github.com/antonL95/promptstor/internal/fsx"
)

const ReasonExternal = "managed externally: "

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
