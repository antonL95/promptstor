package claudecode_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/testenv"
)

func TestRecordedEmptyFieldsFollowTheTransport(t *testing.T) {
	tg := adapter.Target{Env: testenv.Home(t, t.TempDir()), Scope: adapter.ScopeUser, ProjectRoot: t.TempDir(), Selected: []adapter.ToolID{adapter.ClaudeCode}}
	it := library.Item{
		ID: "ps_moved", Kind: library.KindMCP, Name: "moved",
		MCP:    &library.MCPServer{Transport: "stdio", Command: "example-moved"},
		Native: map[string]any{adapter.ClaudeCode: map[string]any{"headers": map[string]any{}, "args": []any{}}},
	}

	units, unsupported := export(t, tg, []library.Item{it})

	if len(units) != 1 || len(unsupported) != 0 || string(units[0].Content) != `{"args":[],"command":"example-moved","type":"stdio"}` {
		t.Errorf("units %s unsupported %+v", describe(tg, units), unsupported)
	}
}

func TestLocalScopeLookupResolvesASymlinkedProjectPath(t *testing.T) {
	real := t.TempDir()
	linked := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(real, linked); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	tg := adapter.Target{Env: testenv.Home(t, t.TempDir()), Scope: adapter.ScopeProject, ProjectRoot: linked, Selected: []adapter.ToolID{adapter.ClaudeCode}}
	data, err := json.Marshal(map[string]any{"projects": map[string]any{resolved: map[string]any{"mcpServers": map[string]any{"search": map[string]any{"type": "stdio", "command": "example-search"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tg.Env.Home, ".claude.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	units, unsupported := export(t, tg, []library.Item{{ID: "ps_search", Kind: library.KindMCP, Name: "search", MCP: &library.MCPServer{Transport: "stdio", Command: "example-search"}}})

	if len(units) != 0 || len(unsupported) != 1 || !adapter.Provided(unsupported[0]) {
		t.Errorf("units %s unsupported %+v", describe(tg, units), unsupported)
	}
}

func TestProjectServerHeldInLocalScopeIsReportedNotWritten(t *testing.T) {
	tg := adapter.Target{Env: testenv.Home(t, t.TempDir()), Scope: adapter.ScopeProject, ProjectRoot: t.TempDir(), Selected: []adapter.ToolID{adapter.ClaudeCode}}
	state := map[string]any{
		"projects": map[string]any{
			tg.ProjectRoot: map[string]any{
				"mcpServers": map[string]any{
					"search": map[string]any{"type": "stdio", "command": "example-search", "args": []string{}, "env": map[string]any{}},
					"lint":   map[string]any{"type": "stdio", "command": "example-lint", "args": []string{"--strict"}},
				},
			},
		},
	}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(tg.Env.Home, ".claude.json")
	if err := os.WriteFile(statePath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	server := func(id, name, command string) library.Item {
		return library.Item{ID: library.ID(id), Kind: library.KindMCP, Name: name, MCP: &library.MCPServer{Transport: "stdio", Command: command}}
	}

	units, unsupported := export(t, tg, []library.Item{server("ps_search", "search", "example-search"), server("ps_lint", "lint", "example-lint"), server("ps_docs", "docs", "example-docs")})

	if len(units) != 1 || units[0].Key != "/mcpServers/docs" {
		t.Errorf("units %s", describe(tg, units))
	}
	reasons := map[string]string{}
	for _, u := range unsupported {
		reasons[u.Name] = u.Reason
	}
	if reasons["search"] != adapter.ProvidedBy(statePath) {
		t.Errorf("search %q, want provided by %s", reasons["search"], statePath)
	}
	if !adapter.IsShadowConflict(adapter.Unsupported{Reason: reasons["lint"]}) {
		t.Errorf("lint %q, want a conflict", reasons["lint"])
	}
}
