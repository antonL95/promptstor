package cli

import (
	"testing"

	"github.com/antonL95/promptstor/internal/library"
)

func TestSyncOfANewSkillLeavesTheOpencodeGuardCurrent(t *testing.T) {
	d := sandboxDeps(t)
	mustRun(t, d, "doctor", "--yes")
	skill := library.Item{ID: library.NewID(), Kind: library.KindSkill, Name: "changelog", Description: "Write the changelog.", Body: "Write the changelog entry.\n", Layer: library.LayerPersonal}
	if _, err := library.WriteItem(d.Env.LibraryDir(), skill); err != nil {
		t.Fatal(err)
	}

	out := mustRun(t, d, "sync")

	found, code := checkFindings(t, d)
	for _, f := range found {
		if f.Kind.BlocksClean() {
			t.Errorf("after sync: %s %s %s %s %s", f.Kind, f.Tool, f.Name, f.Path, f.Detail)
		}
	}
	if code != 0 {
		t.Errorf("doctor --check exits %d after sync:\n%s", code, out)
	}
	if t.Failed() {
		t.Logf("findings: %v", found)
	}
}
