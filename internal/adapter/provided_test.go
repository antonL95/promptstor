package adapter_test

import (
	"reflect"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
)

func TestEmptyFieldsOfAnotherTransportAreDropped(t *testing.T) {
	native := map[string]any{"headers": map[string]any{}, "args": []any{}, "headersHelper": "/opt/example/helper", "url": map[string]any{"x": 1}}

	got := adapter.KeepEmptyFieldsFor(native, []string{"args", "env", "headers", "url"}, []string{"args", "env"})

	want := map[string]any{"args": []any{}, "headersHelper": "/opt/example/helper", "url": map[string]any{"x": 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if _, kept := native["headers"]; !kept {
		t.Error("the input map was changed")
	}
}

func TestSameServerIgnoresEmptyFields(t *testing.T) {
	cases := map[string]struct {
		a, b string
		want bool
	}{
		"equal":                {`{"type":"stdio","command":"x"}`, `{"command":"x","type":"stdio"}`, true},
		"empty args and env":   {`{"type":"stdio","command":"x"}`, `{"type":"stdio","command":"x","args":[],"env":{}}`, true},
		"disabled false":       {`{"type":"local","command":["x"],"disabled":false}`, `{"type":"local","command":["x"]}`, true},
		"different args":       {`{"type":"stdio","command":"x","args":["a"]}`, `{"type":"stdio","command":"x"}`, false},
		"disabled true":        {`{"type":"local","command":["x"],"disabled":true}`, `{"type":"local","command":["x"]}`, false},
		"nested empty is kept": {`{"type":"local","command":["x"],"timeout":{}}`, `{"type":"local","command":["x"],"timeout":{"startup":1}}`, false},
		"not an object":        {`[]`, `[]`, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := adapter.SameServer([]byte(c.a), []byte(c.b)); got != c.want {
				t.Errorf("SameServer(%s, %s) = %v, want %v", c.a, c.b, got, c.want)
			}
		})
	}
}
