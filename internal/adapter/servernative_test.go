package adapter_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
)

func TestServerNative(t *testing.T) {
	item := func(native map[string]any) library.Item {
		return library.Item{Kind: library.KindMCP, Name: "docs", Native: native}
	}
	cases := map[string]struct {
		it         library.Item
		tool       string
		wantFields string
		wantReason string
	}{
		"own fields": {
			it:         item(map[string]any{adapter.ClaudeCode: map[string]any{"headersHelper": "/opt/example/helper"}}),
			tool:       adapter.ClaudeCode,
			wantFields: "headersHelper",
		},
		"another tool needs a field": {
			it:         item(map[string]any{adapter.ClaudeCode: map[string]any{"headersHelper": "/opt/example/helper"}}),
			tool:       adapter.Codex,
			wantReason: "claude-code settings (headersHelper)",
		},
		"another tool only tunes a timeout": {
			it:   item(map[string]any{adapter.Codex: map[string]any{"startup_timeout_sec": 20}}),
			tool: adapter.ClaudeCode,
		},
		"another tool only keeps empty fields": {
			it:   item(map[string]any{adapter.ClaudeCode: map[string]any{"args": []any{}, "env": map[string]any{}}}),
			tool: adapter.Codex,
		},
		"own native is not a map": {
			it:         item(map[string]any{adapter.Codex: "x"}),
			tool:       adapter.Codex,
			wantReason: "must be a map",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			fields, reason := adapter.ServerNative(c.it, c.tool)
			if c.wantReason == "" && reason != "" || !strings.Contains(reason, c.wantReason) {
				t.Errorf("reason %q, want %q", reason, c.wantReason)
			}
			var keys []string
			for key := range fields {
				keys = append(keys, key)
			}
			if got := strings.Join(keys, ","); got != c.wantFields {
				t.Errorf("fields %q, want %q", got, c.wantFields)
			}
		})
	}
}

func TestNativeServerFieldsKeepsUnknownFieldsAndRefusesSecrets(t *testing.T) {
	var fields map[string]any
	decoder := json.NewDecoder(strings.NewReader(`{"command":"x","timeout":{"startup":60000},"auth":{"CLIENT_SECRET":"fixture-value"}}`))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		t.Fatal(err)
	}

	native, secret := adapter.NativeServerFields(fields, []string{"command"})

	if strings.Join(secret, ",") != "auth" {
		t.Errorf("secret fields %v, want auth", secret)
	}
	timeout, _ := native["timeout"].(map[string]any)
	if len(native) != 1 || timeout["startup"] != int64(60000) {
		t.Errorf("native %#v, want the timeout as a whole number", native)
	}
}
