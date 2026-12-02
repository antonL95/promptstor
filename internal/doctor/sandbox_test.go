package doctor_test

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/backup"
	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/drift"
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
	out, _ := firstRunWith(t, env, doctor.Options{Details: true})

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

func TestSandboxFirstRunStoresOneItemPerVersion(t *testing.T) {
	env := sandboxHome(t)
	firstRun(t, env)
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

func TestSandboxFirstRunWritesEachPermissionOnce(t *testing.T) {
	env := sandboxHome(t)
	out, _ := firstRun(t, env)

	claude := read(t, settings(env))
	for rule, want := range map[string]int{
		`"Bash(security:*)"`:             1,
		`"Bash(security *)"`:             0,
		`"Read(~/Library/Keychains/**)"`: 1,
		`"Edit(~/Library/Keychains/**)"`: 1,
		`"Bash(git status:*)"`:           1,
	} {
		if got := strings.Count(claude, rule); got != want {
			t.Errorf("settings.json holds %s %d times, want %d\n%s\n%s", rule, got, want, claude, out)
		}
	}
	var keychain []library.Item
	for _, it := range libraryItems(t, env) {
		if it.Kind == library.KindPermission && it.Portable != nil && slices.Contains(it.Portable.DenyPaths, "~/Library/Keychains/**") {
			keychain = append(keychain, it)
		}
	}
	if len(keychain) != 1 {
		t.Fatalf("the Keychain deny is stored in %d permission items, want one", len(keychain))
	}
	for _, tool := range []string{"antigravity", "claude-code", "codex", "gemini-cli", "opencode"} {
		if !slices.Contains(keychain[0].Targets.Include, tool) {
			t.Errorf("the Keychain deny targets %v, which lacks %s", keychain[0].Targets.Include, tool)
		}
	}
}

func TestSandboxFirstRunSharesDeniesAndKeepsAllows(t *testing.T) {
	env := sandboxHome(t)
	_, s := firstRun(t, env)
	for _, q := range s.asked {
		if !strings.Contains(q, choosePrimary) && !strings.HasPrefix(q, applyChanges) {
			t.Errorf("doctor asked %q beside the primary and the summary", q)
		}
	}
	for _, it := range libraryItems(t, env) {
		if it.Kind != library.KindPermission {
			continue
		}
		got := strings.Join(it.Targets.Include, ",")
		switch {
		case it.Portable != nil && len(it.Portable.DenyCommands)+len(it.Portable.DenyPaths) > 0 && len(it.Portable.AllowMCPServers) == 0:
			if got != "antigravity,claude-code,codex,gemini-cli,opencode" {
				t.Errorf("deny %q targets %s, want every agent", it.Name, got)
			}
		case len(it.Targets.Include) != 1:
			t.Errorf("allow %q targets %s, want its own agent", it.Name, got)
		}
	}
}

func TestSandboxFirstRunConverges(t *testing.T) {
	env := sandboxHome(t)
	first, _ := firstRun(t, env)
	for _, f := range checkReport(t, env).Findings {
		if f.Kind != drift.KindAckRequired && f.Kind.BlocksClean() {
			t.Errorf("after the first run: %s %s %s %s", f.Kind, f.Tool, f.Name, f.Detail)
		}
	}
	run(t, env, &script{answers: []answer{{acknowledge, "yes"}, {syncNow, "yes"}}}, doctor.Options{})
	out, code := run(t, env, &script{}, doctor.Options{Check: true})
	if code != 0 {
		t.Errorf("doctor --check after acknowledging exits %d:\n%s\n--- first run\n%s", code, out, first)
	}
}

var undoCommand = regexp.MustCompile(`(?m)^Undo everything: promptstor restore (\S+)$`)

func TestSandboxUndoEverythingRemovesTheGeminiPolicyFile(t *testing.T) {
	env := sandboxHome(t)
	env.StateHome = filepath.Join(t.TempDir(), "state")
	own := filepath.Join(env.ConfigHome, "promptstor")
	before := testenv.TreeHashWithout(t, env.Home, own)
	out, _ := firstRun(t, env)
	run(t, env, &script{answers: []answer{{acknowledge, "yes"}, {syncNow, "yes"}}}, doctor.Options{})
	policy := filepath.Join(env.Home, ".gemini", "policies", "promptstor.toml")
	if !exists(policy) {
		t.Fatalf("the first run did not create %s\n%s", policy, out)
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
	if after := testenv.TreeHashWithout(t, env.Home, own); after != before {
		t.Errorf("restoring %s did not bring the home back: %+v", match[1], restored.Actions)
	}
}

func ackRequired(t *testing.T, env paths.Env) map[string]bool {
	t.Helper()
	tools := map[string]bool{}
	for _, f := range findings(checkReport(t, env), drift.KindAckRequired) {
		tools[f.Tool+" "+f.Name] = true
	}
	return tools
}

func TestImportedDenyIsAcknowledgedForItsSourceTool(t *testing.T) {
	env := sandboxHome(t)
	firstRun(t, env)
	got := ackRequired(t, env)
	for _, source := range []string{"antigravity", "claude-code", "opencode"} {
		if got[source+" Permissions from antigravity, claude-code, opencode"] {
			t.Errorf("the deny waits for an acknowledgement in %s, which it came from", source)
		}
	}
	if got["claude-code Permissions from claude-code"] {
		t.Error("the claude-code deny waits for an acknowledgement in claude-code")
	}
}

func TestSharedDenyIsAcknowledgedForTheAgentsTheSummaryNames(t *testing.T) {
	env := sandboxHome(t)
	_, s := firstRun(t, env)
	summary := s.asked[len(s.asked)-1]
	for _, want := range []string{"Codex: cannot enforce 1 deny.", "Gemini CLI: enforces 1 deny only partly."} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary lacks %q:\n%s", want, summary)
		}
	}
	if got := ackRequired(t, env); len(got) != 0 {
		t.Errorf("acknowledgements still asked after the summary named them: %v", got)
	}
}

func TestImportedDenyAckLapsesWhenTheItemChanges(t *testing.T) {
	env := sandboxHome(t)
	firstRun(t, env)
	for _, it := range libraryItems(t, env) {
		if it.Kind == library.KindPermission && it.Portable != nil && slices.Contains(it.Portable.DenyPaths, "~/Library/Keychains/**") {
			it.Portable.DenyPaths = append(it.Portable.DenyPaths, "~/.example-secrets/**")
			if _, err := library.WriteItem(env.LibraryDir(), it); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := ackRequired(t, env); !got["opencode Permissions from antigravity, claude-code, opencode"] {
		t.Errorf("a changed deny kept its import acknowledgement: %v", got)
	}
}

func TestSandboxFirstRunReportsNoRuntimeGrants(t *testing.T) {
	env := sandboxHome(t)
	firstRun(t, env)
	if grants := findings(checkReport(t, env), drift.KindRuntimeGrant); len(grants) != 0 {
		t.Errorf("main settings allow rules are reported as runtime grants:\n%v", grants)
	}
}
