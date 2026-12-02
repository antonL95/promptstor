package cli

import (
	"path/filepath"
	"regexp"
	"testing"

	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/testenv"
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

var syncSnapshot = regexp.MustCompile(`(?m)^snapshot (\S+)$`)

func TestConvergedSyncIsUndoneByTheOneSnapshotItPrints(t *testing.T) {
	d := sandboxDeps(t)
	mustRun(t, d, "doctor", "--yes")
	skill := library.Item{ID: library.NewID(), Kind: library.KindSkill, Name: "changelog", Description: "Write the changelog.", Body: "Write the changelog entry.\n", Layer: library.LayerPersonal}
	if _, err := library.WriteItem(d.Env.LibraryDir(), skill); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(d.Env.ConfigHome, "promptstor")
	before := testenv.TreeHashWithout(t, d.Env.Home, own)

	out := mustRun(t, d, "sync")

	ids := syncSnapshot.FindAllStringSubmatch(out, -1)
	if len(ids) != 1 {
		t.Fatalf("sync printed %d snapshots, want one:\n%s", len(ids), out)
	}
	restored := mustRun(t, d, "restore", ids[0][1])
	if after := testenv.TreeHashWithout(t, d.Env.Home, own); after != before {
		t.Errorf("restoring %s did not bring the agent files back:\n%s", ids[0][1], restored)
	}
}
