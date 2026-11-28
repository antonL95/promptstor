package doctor_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/paths"
)

const dotfilesServers = `{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "tracker": { "type": "local", "command": ["example-tracker", "--verbose"], "environment": { "MODE": "readonly" } },
      "docs": { "type": "remote", "url": "https://docs.example.com/mcp" }
    }
  }
}
`

func linkedOpencode(t *testing.T) (paths.Env, string, string, string) {
	t.Helper()
	env := fixtureHome(t)
	dotfiles := filepath.Join(env.Home, "dotfiles", "opencode.json")
	config := filepath.Join(env.Home, ".config", "opencode")
	jsonc := filepath.Join(config, "opencode.jsonc")
	linked := filepath.Join(config, "opencode.json")
	for path, content := range map[string]string{dotfiles: dotfilesServers, jsonc: "{\n  \"$schema\": \"https://opencode.ai/config.json\"\n}\n"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(dotfiles, linked); err != nil {
		t.Fatal(err)
	}
	return env, dotfiles, linked, jsonc
}

func TestFirstRunWritesNoShadowCopyOfServersOpencodeAlreadyLoads(t *testing.T) {
	env, _, linked, jsonc := linkedOpencode(t)

	out, _ := firstRun(t, env, answer{keepInSync, "claude-code,codex,opencode"})

	if got := read(t, jsonc); strings.Contains(got, "example-tracker") || strings.Contains(got, "docs.example.com") {
		t.Errorf("opencode.jsonc holds a shadow copy:\n%s", got)
	}
	for _, name := range []string{"tracker", "docs"} {
		if !strings.Contains(out, "opencode: "+name+" provided by "+linked) {
			t.Errorf("plan does not show %s as provided by opencode.json:\n%s", name, out)
		}
	}
	check, code := run(t, env, &script{}, doctor.Options{Check: true})
	if code != 0 {
		t.Errorf("doctor --check exit %d:\n%s", code, check)
	}
}

func TestChangedLoadedServerIsAConflictNotAWrite(t *testing.T) {
	env, dotfiles, linked, jsonc := linkedOpencode(t)
	firstRun(t, env, answer{keepInSync, "claude-code,codex,opencode"})
	if err := os.WriteFile(dotfiles, []byte(strings.Replace(dotfilesServers, "--verbose", "--quiet", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	before := read(t, jsonc)

	check, code := run(t, env, &script{}, doctor.Options{Check: true})

	if code != 1 || !strings.Contains(check, "conflict: defined in "+linked) {
		t.Errorf("doctor --check exit %d, want a conflict naming %s:\n%s", code, linked, check)
	}
	run(t, env, &script{answers: []answer{{syncNow, "yes"}, {applyChanges, "yes"}}}, doctor.Options{})
	if got := read(t, jsonc); got != before {
		t.Errorf("opencode.jsonc was written after the conflict:\n%s", got)
	}
}
