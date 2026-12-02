package mdimport_test

import (
	"testing"

	"github.com/antonL95/promptstor/internal/mdimport"
)

func TestOnlyImports(t *testing.T) {
	cases := map[string]bool{
		"@~/notes/review.md":          true,
		"  @a.md @b.md ":              true,
		"See @a.md for details":       false,
		"":                            false,
		"`@a.md`":                     false,
		"plain text without imports.": false,
	}
	for line, want := range cases {
		if got := mdimport.OnlyImports(line, mdimport.Claude); got != want {
			t.Errorf("OnlyImports(%q) = %v, want %v", line, got, want)
		}
	}
}
