package doctor_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/testenv"
)

func TestReviewPrintsTheGroupedReport(t *testing.T) {
	clean := fixtureHome(t)
	firstRun(t, clean)
	inSync, code := run(t, clean, &script{}, doctor.Options{DryRun: true})
	if code != 0 {
		t.Errorf("clean review exit %d", code)
	}
	testenv.Golden(t, filepath.Join("testdata", "golden", "review-insync.txt"), withoutHome(clean, inSync))

	drifted := driftedHome(t)
	out, code := run(t, drifted, &script{}, doctor.Options{DryRun: true})
	if code != 1 {
		t.Errorf("drift review exit %d", code)
	}
	testenv.Golden(t, filepath.Join("testdata", "golden", "review-drift.txt"), withoutHome(drifted, out))
}

func TestReviewFoldsTheSymlinkNoteIntoKnownLimits(t *testing.T) {
	env := fixtureHome(t)
	dotfiles := filepath.Join(env.Home, "dotfiles", "AGENTS.md")
	write(t, dotfiles, read(t, codexMD(env)))
	if err := os.Remove(codexMD(env)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../dotfiles/AGENTS.md", codexMD(env)); err != nil {
		t.Fatal(err)
	}
	firstRun(t, env)
	if len(findings(checkReport(t, env), drift.KindSymlinked)) == 0 {
		t.Fatal("no symlinked finding, the check proves nothing")
	}
	out, _ := run(t, env, &script{}, doctor.Options{DryRun: true})
	note := "~/.codex/AGENTS.md is a symlink; PromptStor leaves it to whoever manages the link"
	if n := strings.Count(out, note); n != 1 {
		t.Fatalf("the symlink note shows %d times:\n%s", n, out)
	}
	if known := strings.Index(out, "Known limits"); known < 0 || strings.Index(out, note) < known {
		t.Errorf("the symlink note is not among the known limits:\n%s", out)
	}
}

func TestReviewJSONStaysTheDriftReport(t *testing.T) {
	env := driftedHome(t)
	var want bytes.Buffer
	if err := drift.RenderJSON(&want, checkReport(t, env)); err != nil {
		t.Fatal(err)
	}
	out, _ := run(t, env, &script{}, doctor.Options{DryRun: true, JSON: true})
	if !strings.HasPrefix(out, want.String()) || strings.Contains(out, "Known limits") {
		t.Errorf("--json review:\n%s", out)
	}
}
