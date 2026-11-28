package opencode_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
)

const linkedServers = `{
  "mcp": {
    "servers": {
      "tracker": { "type": "local", "command": ["example-tracker", "--verbose"], "environment": { "MODE": "readonly" } },
      "docs": { "type": "remote", "url": "https://docs.example.com/mcp" }
    }
  }
}
`

func TestHandWrittenCopyInTheWrittenFileIsAConflict(t *testing.T) {
	tg, _, jsonc := linkedConfig(t)
	servers := serversOf(importFrom(t, tg).Items)
	write(t, jsonc, `{"mcp":{"servers":{"tracker":{"type":"local","command":["example-tracker","--quiet"],"environment":{"MODE":"readonly"}}}}}`)

	units, unsupported := export(t, tg, servers...)

	reasons := map[string]string{}
	for _, u := range unsupported {
		reasons[u.Name] = u.Reason
	}
	for _, u := range unsupported {
		if u.Name == "tracker" && u.Overrides != linked(tg) {
			t.Errorf("tracker overrides %q, want %s", u.Overrides, linked(tg))
		}
	}
	if want := adapter.ShadowConflict(jsonc, adapter.OpenCode); reasons["tracker"] != want {
		t.Errorf("tracker %q, want %q", reasons["tracker"], want)
	}
	if !adapter.Provided(adapter.Unsupported{Reason: reasons["docs"]}) {
		t.Errorf("docs %q, want provided", reasons["docs"])
	}
	if len(units) != 0 {
		t.Errorf("units %s", describe(tg, units))
	}
}

func TestEffectiveCopyInTheWrittenFileThatEqualsTheLibraryIsNotAConflict(t *testing.T) {
	tg, _, jsonc := linkedConfig(t)
	servers := serversOf(importFrom(t, tg).Items)
	write(t, filepath.Join(tg.Env.Home, "dotfiles", "opencode.json"), strings.Replace(linkedServers, "--verbose", "--quiet", 1))
	write(t, jsonc, `{"mcp":{"servers":{"tracker":{"type":"local","command":["example-tracker","--verbose"],"environment":{"MODE":"readonly"}}}}}`)

	units, unsupported := export(t, tg, servers...)

	var tracker adapter.Unsupported
	for _, u := range unsupported {
		if u.Name == "tracker" {
			tracker = u
		}
	}
	if tracker.Reason != adapter.ProvidedOver(jsonc, linked(tg)) || !adapter.Provided(tracker) || tracker.Overrides != linked(tg) {
		t.Errorf("tracker %+v, want provided by %s overriding %s", tracker, jsonc, linked(tg))
	}
	for _, u := range units {
		if u.Path == jsonc && u.Key == "/mcp/servers/tracker" {
			t.Errorf("wrote a unit for a copy opencode already uses: %s", u.Content)
		}
	}
}

func linked(tg adapter.Target) string { return configDir(tg, "opencode.json") }

func TestLaterProjectFileDecidesWhichDefinitionIsInEffect(t *testing.T) {
	tg := emptyTarget(t, adapter.ScopeProject)
	write(t, filepath.Join(tg.ProjectRoot, "opencode.jsonc"), `{"mcp":{"servers":{"lint":{"type":"local","command":["example-lint","--loose"]}}}}`)
	later := filepath.Join(tg.ProjectRoot, ".opencode", "opencode.jsonc")
	write(t, later, `{"mcp":{"servers":{"lint":{"type":"local","command":["example-lint"]}}}}`)

	units, unsupported := export(t, tg, server("ps_lint", "lint", local("example-lint")))

	want := []adapter.Unsupported{unsupportedFor("ps_lint", "lint", adapter.ProvidedBy(later), false)}
	if len(units) != 0 || !reflect.DeepEqual(unsupported, want) {
		t.Errorf("units %s unsupported %+v", describe(tg, units), unsupported)
	}
}

func TestRecordedEmptyFieldsFollowTheTransport(t *testing.T) {
	tg := emptyTarget(t, adapter.ScopeUser)
	it := server("ps_moved", "moved", library.MCPServer{Transport: "http", URL: "https://moved.example.com/mcp"})
	it.Native = map[string]any{adapter.OpenCode: map[string]any{"environment": map[string]any{}, "headers": map[string]any{}}}

	units, _ := export(t, tg, it)

	if len(units) != 1 || string(units[0].Content) != `{"headers":{},"type":"remote","url":"https://moved.example.com/mcp"}` {
		t.Errorf("units %s", describe(tg, units))
	}
}

func TestServerEqualButForEmptyFieldsIsProvided(t *testing.T) {
	tg, linked, _ := linkedConfig(t)
	write(t, filepath.Join(tg.Env.Home, "dotfiles", "opencode.json"), `{"mcp":{"servers":{"plain":{"type":"local","command":["example-plain"],"environment":{},"disabled":false}}}}`)

	units, unsupported := export(t, tg, server("ps_plain", "plain", local("example-plain")))

	want := []adapter.Unsupported{unsupportedFor("ps_plain", "plain", adapter.ReasonProvidedBy+linked, false)}
	if len(units) != 0 || !reflect.DeepEqual(unsupported, want) {
		t.Errorf("units %s unsupported %+v", describe(tg, units), unsupported)
	}
}

func linkedConfig(t *testing.T) (adapter.Target, string, string) {
	t.Helper()
	tg := emptyTarget(t, adapter.ScopeUser)
	dotfiles := filepath.Join(tg.Env.Home, "dotfiles", "opencode.json")
	write(t, dotfiles, linkedServers)
	linked := configDir(tg, "opencode.json")
	if err := os.MkdirAll(filepath.Dir(linked), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfiles, linked); err != nil {
		t.Fatal(err)
	}
	jsonc := configDir(tg, "opencode.jsonc")
	write(t, jsonc, "{\n  \"$schema\": \"https://opencode.ai/config.json\"\n}\n")
	return tg, linked, jsonc
}

func serversOf(items []library.Item) []library.Item {
	var servers []library.Item
	for i, it := range items {
		if it.Kind == library.KindMCP {
			it.ID = library.ID("ps_" + it.Name)
			servers = append(servers, it)
			items[i] = it
		}
	}
	return servers
}

func TestServersInAnotherLoadedFileAreProvidedNotCopied(t *testing.T) {
	tg, linked, jsonc := linkedConfig(t)
	servers := serversOf(importFrom(t, tg).Items)
	if len(servers) != 2 {
		t.Fatalf("imported servers %+v", servers)
	}

	units, unsupported := export(t, tg, servers...)

	for _, u := range units {
		if u.Path == jsonc {
			t.Errorf("wrote a shadow copy into opencode.jsonc: %s %s", u.Key, u.Content)
		}
	}
	want := []adapter.Unsupported{
		unsupportedFor("ps_docs", "docs", adapter.ReasonProvidedBy+linked, false),
		unsupportedFor("ps_tracker", "tracker", adapter.ReasonProvidedBy+linked, false),
	}
	if !reflect.DeepEqual(unsupported, want) {
		t.Errorf("unsupported %+v\nwant %+v", unsupported, want)
	}
	for _, change := range diff(t, units) {
		if change.Op != plan.OpNoop || change.Blocked != "" {
			t.Errorf("%s %s %q", change.Op, relative(tg, change.Path), change.Blocked)
		}
	}
}

func TestServerThatDiffersFromAnotherLoadedFileIsAConflict(t *testing.T) {
	tg, linked, jsonc := linkedConfig(t)
	servers := serversOf(importFrom(t, tg).Items)
	for i := range servers {
		if servers[i].Name == "tracker" {
			changed := *servers[i].MCP
			changed.Args = []string{"--quiet"}
			servers[i].MCP = &changed
		}
	}

	units, unsupported := export(t, tg, servers...)

	for _, u := range units {
		if u.Path == jsonc {
			t.Errorf("wrote a second definition into opencode.jsonc: %s %s", u.Key, u.Content)
		}
	}
	var conflict *adapter.Unsupported
	for i, u := range unsupported {
		if u.Name == "tracker" {
			conflict = &unsupported[i]
		}
	}
	if conflict == nil || !strings.HasPrefix(conflict.Reason, adapter.ReasonDefinedIn+linked) || !adapter.IsShadowConflict(*conflict) {
		t.Errorf("tracker not reported as a conflict naming %s: %+v", linked, unsupported)
	}
}
