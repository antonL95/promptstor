package doctor

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/config"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/testenv"
)

var undoHint = regexp.MustCompile(`; undo what was written with: promptstor restore (\S+)$`)

type failingWriter struct{ from string }

var errClosedOutput = errors.New("output closed")

func (w failingWriter) Write(b []byte) (int, error) {
	if strings.Contains(string(b), w.from) {
		return 0, errClosedOutput
	}
	return len(b), nil
}

func recoveryHome(t *testing.T) paths.Env {
	t.Helper()
	env := summaryHome(t)
	env.StateHome = filepath.Join(t.TempDir(), "state")
	return env
}

func TestFailureAfterTheSnapshotNamesTheUndoCommand(t *testing.T) {
	env := recoveryHome(t)
	own := filepath.Join(env.ConfigHome, "promptstor")
	claude := filepath.Join(env.Home, ".claude", "CLAUDE.md")
	original := contentOf(t, claude)
	before := testenv.TreeHashWithout(t, env.Home, own)
	editBetweenSnapshotAndMove := func(cfg config.Config) (engine.Engine, error) {
		appendFile(t, filepath.Join(env.Home, ".codex", "AGENTS.md"), "\n## Late\n\nWritten during apply.\n")
		e := replaceEngine(env)
		e.Config = cfg
		return e, nil
	}

	_, err := Run(replaceEngine(env), &summaryPrompter{}, io.Discard, Options{Primary: adapter.Codex, Reconfigure: editBetweenSnapshotAndMove})

	if err == nil || !strings.Contains(err.Error(), "changed since the preview") {
		t.Fatalf("error %v, want the changed file", err)
	}
	match := undoHint.FindStringSubmatch(err.Error())
	if match == nil {
		t.Fatalf("error names no undo command: %v", err)
	}
	if contentOf(t, claude) == original {
		t.Fatal("the failed run wrote nothing, so there is nothing to undo")
	}
	if _, err := replaceEngine(env).Backups().Restore(match[1], "", false); err != nil {
		t.Fatal(err)
	}
	if testenv.TreeHashWithout(t, env.Home, own) != before {
		t.Errorf("restoring %s did not bring the home back", match[1])
	}
}

func TestOutputFailureAfterApplyNamesTheUndoCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		opt  Options
		from string
	}{
		"result": {Options{Yes: true}, "Done."},
		"json":   {Options{Yes: true, JSON: true}, "\"tools\""},
	} {
		t.Run(name, func(t *testing.T) {
			env := recoveryHome(t)

			_, err := Run(replaceEngine(env), &refusingPrompter{}, failingWriter{from: tc.from}, tc.opt)

			if !errors.Is(err, errClosedOutput) || !undoHint.MatchString(err.Error()) {
				t.Errorf("error %v, want the write error and the undo command", err)
			}
		})
	}
}

func TestJSONCarriesTheFirstRunSnapshot(t *testing.T) {
	for name, dryRun := range map[string]bool{"applied": false, "dry run": true} {
		t.Run(name, func(t *testing.T) {
			env := recoveryHome(t)
			var out strings.Builder

			if _, err := Run(replaceEngine(env), &refusingPrompter{}, &out, Options{JSON: true, Yes: !dryRun, DryRun: dryRun, Primary: adapter.Codex}); err != nil {
				t.Fatalf("doctor: %v\n%s", err, out.String())
			}

			var doc map[string]any
			if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
				t.Fatalf("decode: %v\n%s", err, out.String())
			}
			cfg, _, err := config.Load(env.ConfigFile())
			if err != nil {
				t.Fatal(err)
			}
			if got, found := doc["snapshot"]; !found || got != cfg.FirstRunSnapshot || (cfg.FirstRunSnapshot == "") != dryRun {
				t.Errorf("snapshot %v present %v, config records %q", got, found, cfg.FirstRunSnapshot)
			}
		})
	}
}
