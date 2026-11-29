package cli

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/testenv"
)

const sandboxBinary = "/opt/example/bin/promptstor"

func sandboxDeps(t *testing.T) Deps {
	t.Helper()
	env := testenv.Home(t, filepath.Join("..", "doctor", "testdata", "sandbox", "home"))
	env.StateHome = filepath.Join(t.TempDir(), "state")
	d := deps(env)
	d.Binary = sandboxBinary
	return d
}

func checkFindings(t *testing.T, d Deps) ([]drift.Finding, int) {
	t.Helper()
	out, err := run(t, d, "doctor", "--check", "--json")
	code := 0
	var exit ExitCode
	if errors.As(err, &exit) {
		code = int(exit)
	} else if err != nil {
		t.Fatalf("doctor --check: %v\n%s", err, out)
	}
	var report struct {
		Findings []drift.Finding `json:"findings"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("decode the check report: %v\n%s", err, out)
	}
	return report.Findings, code
}

var firstRunSnapshot = regexp.MustCompile(`(?m)^Undo everything: promptstor restore (\S+)$`)

func TestSandboxUndoEverythingRestoresTheHome(t *testing.T) {
	d := sandboxDeps(t)
	own := filepath.Join(d.Env.ConfigHome, "promptstor")
	before := testenv.TreeHashWithout(t, d.Env.Home, own)

	first := mustRun(t, d, "doctor", "--yes")
	match := firstRunSnapshot.FindStringSubmatch(first)
	if match == nil {
		t.Fatalf("the first run printed no undo command:\n%s", first)
	}
	out, err := run(t, d, "restore", match[1])
	if err != nil {
		t.Fatalf("restore %s: %v\n%s", match[1], err, out)
	}
	if after := testenv.TreeHashWithout(t, d.Env.Home, own); after != before {
		t.Errorf("restoring the first-run snapshot did not bring the home back\n%s", out)
	}
}

func TestSandboxFirstRunLeavesNothingPending(t *testing.T) {
	d := sandboxDeps(t)
	first := mustRun(t, d, "doctor", "--yes", "--details")

	found, _ := checkFindings(t, d)
	for _, f := range found {
		switch f.Kind {
		case drift.KindPending, drift.KindMissing, drift.KindHandEdit, drift.KindDiffers, drift.KindSharedConflict:
			t.Errorf("after the first run: %s %s %s %s %s", f.Kind, f.Tool, f.Name, f.Path, f.Detail)
		}
	}
	if got := strings.Count(first, "\nsnapshot "); got != 2 {
		t.Errorf("the first run took %d change snapshots, want one per pass", got)
	}
	if t.Failed() {
		t.Logf("first run:\n%s", first)
	}
}
