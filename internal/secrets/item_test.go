package secrets_test

import (
	"testing"

	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/secrets"
)

func TestItemHoldsLiteral(t *testing.T) {
	cases := map[string]struct {
		it   library.Item
		want bool
	}{
		"plain rule":      {it: library.Item{Body: "Write in plain language.\n"}},
		"rule with token": {it: library.Item{Body: "Use API_TOKEN=fixture-literal-0003 here.\n"}, want: true},
		"placeholder":     {it: library.Item{Body: "Use API_TOKEN=${env:API_TOKEN} here.\n"}},
		"skill file":      {it: library.Item{Body: "Run it.\n", Files: map[string]library.File{"run.sh": {Data: []byte("API_TOKEN=fixture-literal-0004 ./deploy\n")}}}, want: true},
		"hook native":     {it: library.Item{Native: map[string]any{"claude-code": map[string]any{"command": "curl -H 'Authorization: Bearer fixture-literal-0005'"}}}, want: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := secrets.ItemHoldsLiteral(c.it); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
