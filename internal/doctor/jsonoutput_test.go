package doctor

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/policy"
)

func TestJSONReviewKeepsStdoutToOneDocumentWhileSyncing(t *testing.T) {
	env := differingSkillHome(t)
	cfg := applyFirstRun(t, env, adapter.Codex)
	skill, found := findItem(t, env, library.KindSkill, "testing")
	if !found {
		t.Fatal("the skill is not in the library")
	}
	path, err := library.ItemPath(env.LibraryDir(), skill)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	addFile(t, filepath.Join(env.LibraryDir(), "hooks", "format-check.yaml"), "promptstor:\n  id: ps_0000000000000000000000HK01\nnative:\n  codex:\n    event: PostToolUse\n    matcher: Bash\n    hooks:\n      - type: command\n        command: example-check\n")
	e := replaceEngine(env)
	e.Config = cfg
	if e.Acks, err = policy.LoadAcks(env.AcksPath()); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer

	if _, err := Run(e, applyingPrompter{}, &stdout, Options{JSON: true, Yes: true, Stderr: &stderr}); err != nil {
		t.Fatalf("doctor: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}

	var doc map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout.String())
	}
	for _, want := range []string{
		displayPath(env.Home, claudeSkill(env, "SKILL.md")) + " was replaced on the first run; the original is in snapshot " + cfg.FirstRunSnapshot,
		"\nsnapshot ",
		"wrote ",
		noteCodexHooksLine,
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
		}
	}
}
