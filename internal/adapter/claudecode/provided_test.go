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

func TestProjectServerHeldInLocalScopeIsReportedNotWritten(t *testing.T) {
	tg := adapter.Target{Env: testenv.Home(t, t.TempDir()), Scope: adapter.ScopeProject, ProjectRoot: t.TempDir(), Selected: []adapter.ToolID{adapter.ClaudeCode}}
	state := map[string]any{
		"projects": map[string]any{
			tg.ProjectRoot: map[string]any{
				"mcpServers": map[string]any{
					"search": map[string]any{"type": "stdio", "command": "example-search"},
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
