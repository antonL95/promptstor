package doctor_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/backup"
	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/testenv"
)

func linkIntoDotfiles(t *testing.T, env paths.Env, path, content string) {
	t.Helper()
	target := filepath.Join(env.Home, "dotfiles", filepath.Base(filepath.Dir(path)), filepath.Base(path))
	write(t, target, content)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func TestCheckFailsWhileTheOldSectionStaysInALinkedRulesFile(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	claude := claudeMD(env)
	if !strings.Contains(read(t, claude), "promptstor:begin") {
		t.Fatalf("the first run wrote no section:\n%s", read(t, claude))
	}
	linkIntoDotfiles(t, env, claude, read(t, claude))

	out, code := run(t, env, &script{}, doctor.Options{Check: true})

	if code == 0 || !strings.Contains(out, string(drift.KindLeftBehind)) || !strings.Contains(out, claude) {
		t.Errorf("doctor --check exit %d, want a left-behind finding for %s:\n%s", code, claude, out)
	}
	if exists(filepath.Join(env.Home, ".claude", "rules", "promptstor.md")) {
		t.Error("the side file was written while the old section stays")
	}
}

func TestUndoEverythingRemovesTheSideFiles(t *testing.T) {
	env := sandboxHome(t)
	env.StateHome = filepath.Join(t.TempDir(), "state")
	claude := filepath.Join(env.Home, ".claude", "CLAUDE.md")
	linkIntoDotfiles(t, env, claude, read(t, claude))
	linkIntoDotfiles(t, env, filepath.Join(env.Home, ".gemini", "GEMINI.md"), "## Gemini only\n\nKeep it short.\n")
	linkIntoDotfiles(t, env, filepath.Join(env.Home, ".config", "opencode", "AGENTS.md"), "## opencode only\n\nBe brief.\n")
	settings := read(t, geminiSettings(env))
	jsonc := filepath.Join(env.Home, ".config", "opencode", "opencode.jsonc")
	own := filepath.Join(env.ConfigHome, "promptstor")
	before := testenv.TreeHashWithout(t, env.Home, own)

	out, _ := firstRun(t, env)

	sides := []string{
		filepath.Join(env.Home, ".claude", "rules", "promptstor.md"),
		filepath.Join(env.Home, ".gemini", "promptstor.md"),
		filepath.Join(env.Home, ".config", "opencode", "promptstor.md"),
	}
	for _, side := range sides {
		if !exists(side) {
			t.Fatalf("the first run did not write %s:\n%s", side, out)
		}
	}
	match := undoCommand.FindStringSubmatch(out)
	if match == nil {
		t.Fatalf("no undo command in the first run:\n%s", out)
	}

	restored, err := newEngine(t, env).Backups().Restore(match[1], "", false)
	if err != nil {
		t.Fatal(err)
	}

	for _, a := range restored.Actions {
		if a.Op == backup.OpBlocked {
			t.Errorf("restore blocked %s: %s", a.Path, a.Detail)
		}
	}
	for _, side := range sides {
		if exists(side) {
			t.Errorf("restore left %s", side)
		}
	}
	if got := read(t, geminiSettings(env)); got != settings {
		t.Errorf("settings.json not restored:\n%s", got)
	}
	if exists(jsonc) {
		t.Errorf("restore left %s:\n%s", jsonc, read(t, jsonc))
	}
	if after := testenv.TreeHashWithout(t, env.Home, own); after != before {
		t.Errorf("restoring %s did not bring the home back: %+v", match[1], restored.Actions)
	}
}
