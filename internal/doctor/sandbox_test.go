package doctor_test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/testenv"
)

func sandboxHome(t *testing.T) paths.Env {
	t.Helper()
	return testenv.Home(t, "testdata/sandbox/home")
}

func claudeJSON(env paths.Env) string     { return filepath.Join(env.Home, ".claude.json") }
func codexConfig(env paths.Env) string    { return filepath.Join(env.Home, ".codex", "config.toml") }
func geminiSettings(env paths.Env) string { return filepath.Join(env.Home, ".gemini", "settings.json") }
func opencodeJSON(env paths.Env) string {
	return filepath.Join(env.Home, ".config", "opencode", "opencode.json")
}

func TestSandboxFirstRunKeepsMCPServersPerTool(t *testing.T) {
	env := sandboxHome(t)
	claudeBefore := read(t, claudeJSON(env))
	out, _ := firstRun(t, env)

	if got := read(t, claudeJSON(env)); got != claudeBefore {
		t.Errorf("first run changed the Claude server file\n--- before\n%s\n--- after\n%s\n%s", claudeBefore, got, out)
	}
	for _, path := range []string{claudeJSON(env), geminiSettings(env), opencodeJSON(env)} {
		if strings.Contains(read(t, path), "example-tracker") {
			t.Errorf("the Codex only server was written to %s:\n%s", path, read(t, path))
		}
	}
	codex := read(t, codexConfig(env))
	for _, want := range []string{`command = "example-docs"`, "startup_timeout_sec = 20", "example-tracker"} {
		if !strings.Contains(codex, want) {
			t.Errorf("config.toml lost %q:\n%s", want, codex)
		}
	}
	if strings.Contains(codex, "docs.example.com") {
		t.Errorf("the Claude server overwrote the Codex server:\n%s", codex)
	}
	if !regexp.MustCompile(`(?m)^  differs  .*docs`).MatchString(out) {
		t.Errorf("doctor did not show that docs differs between tools:\n%s", out)
	}
}

func TestSandboxFirstRunSharesAServerWhenAsked(t *testing.T) {
	env := sandboxHome(t)
	_, s := firstRun(t, env,
		answer{`Share MCP server "tracker"`, "yes"},
		answer{`Share MCP server "docs"`, "yes"},
		answer{`Which version of MCP server "docs"`, "the codex version"},
	)
	if !s.wasAsked(`Which version of MCP server "docs" should antigravity, gemini-cli, opencode get?`) {
		t.Errorf("doctor did not ask which docs version to share; asked %q", s.asked)
	}
	tracker, _ := libraryItem(t, env, library.KindMCP, "tracker")
	if got := strings.Join(tracker.Targets.Include, ","); got != "antigravity,claude-code,codex,gemini-cli,opencode" {
		t.Errorf("shared tracker targets %s", got)
	}
	for _, it := range libraryItems(t, env) {
		if it.Kind != library.KindMCP || it.Name != "docs" {
			continue
		}
		want := "claude-code"
		if it.Native["claude-code"] == nil {
			want = "antigravity,codex,gemini-cli,opencode"
		}
		if got := strings.Join(it.Targets.Include, ","); got != want {
			t.Errorf("docs version targets %s, want %s", got, want)
		}
	}
	if !strings.Contains(read(t, opencodeJSONC(env)), "example-tracker") {
		t.Errorf("the shared tracker was not written to opencode")
	}
}

func opencodeJSONC(env paths.Env) string {
	return filepath.Join(env.Home, ".config", "opencode", "opencode.jsonc")
}

func TestSandboxFirstRunStoresOneItemPerVersion(t *testing.T) {
	env := sandboxHome(t)
	_, s := firstRun(t, env)
	if !s.wasAsked(`Share MCP server "tracker"`) {
		t.Errorf("doctor did not offer to share the Codex only server; asked %q", s.asked)
	}
	var docs []library.Item
	for _, it := range libraryItems(t, env) {
		if it.Kind == library.KindMCP && it.Name == "docs" {
			docs = append(docs, it)
		}
	}
	if len(docs) != 2 {
		t.Fatalf("docs is stored as %d items, want one per tool", len(docs))
	}
	for _, it := range docs {
		if len(it.Targets.Include) != 1 {
			t.Errorf("docs item %s targets %v, want its source tool only", it.ID, it.Targets.Include)
		}
	}
	if docs[0].ID == docs[1].ID {
		t.Errorf("both docs items have id %s", docs[0].ID)
	}
	tracker, found := libraryItem(t, env, library.KindMCP, "tracker")
	if !found || strings.Join(tracker.Targets.Include, ",") != "codex" {
		t.Errorf("tracker targets %v, want codex only", tracker.Targets.Include)
	}
	for _, name := range []string{"docs.claude-code.yaml", "docs.codex.yaml"} {
		if !exists(filepath.Join(env.LibraryDir(), "mcp", name)) {
			t.Errorf("library has no mcp/%s", name)
		}
	}
	hook, found := libraryItem(t, env, library.KindHook, "PreToolUse Bash")
	if !found || strings.Join(hook.Targets.Include, ",") != "claude-code" {
		t.Errorf("the Claude hook targets %v, want claude-code only", hook.Targets.Include)
	}
}
