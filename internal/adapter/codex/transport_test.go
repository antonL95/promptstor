package codex_test

import (
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/testenv"
)

func TestRecordedEmptyFieldsFollowTheTransport(t *testing.T) {
	tg := adapter.Target{Env: testenv.Home(t, t.TempDir()), Scope: adapter.ScopeUser, ProjectRoot: t.TempDir(), Selected: []adapter.ToolID{adapter.Codex}}
	it := server("ps_moved", "moved", library.MCPServer{Transport: "http", URL: "https://moved.example.com/mcp"})
	it.Native = map[string]any{adapter.Codex: map[string]any{"args": []any{}, "env": map[string]any{}, "http_headers": map[string]any{}}}

	units, unsupported := export(t, tg, []library.Item{it})

	if len(units) != 1 || len(unsupported) != 0 {
		t.Fatalf("units %d unsupported %+v", len(units), unsupported)
	}
	content := string(units[0].Content)
	if strings.Contains(content, "args") || strings.Contains(content, "env =") || !strings.Contains(content, "http_headers = {}") {
		t.Errorf("content:\n%s", content)
	}
}
