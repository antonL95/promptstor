package doctor_test

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
)

var pickRows = []doctor.PickRow{
	{Label: "local-dev", Options: []string{"Codex", "Claude Code", "Gemini CLI"}, Chosen: 0, Details: []string{"-codex line\n", "-claude line\n", "-gemini line\n"}},
	{Label: "testing", Options: []string{"Codex", "Claude Code"}, Chosen: 1, Details: []string{"-codex testing\n", "-claude testing\n"}},
}

func TestLinePrompterPick(t *testing.T) {
	cases := map[string]struct {
		input string
		yes   bool
		want  []int
	}{
		"enter keeps the chosen":       {input: "\n", want: []int{0, 1}},
		"label equals option":          {input: "local-dev=Claude Code\n", want: []int{1, 1}},
		"numbers":                      {input: "2=1, 1=3\n", want: []int{2, 0}},
		"case is ignored":              {input: "TESTING=codex\n", want: []int{0, 0}},
		"a wrong answer asks again":    {input: "nope=Codex\nlocal-dev=Gemini CLI\n", want: []int{2, 1}},
		"yes keeps the chosen":         {yes: true, want: []int{0, 1}},
		"an unknown option asks again": {input: "testing=Gemini CLI\n\n", want: []int{0, 1}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			p := doctor.LinePrompter(strings.NewReader(tc.input), &out, true, tc.yes)

			got, err := p.Pick("Review the differences", pickRows)

			if err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("Pick = %v, %v, want %v\n%s", got, err, tc.want, out.String())
			}
			if !strings.Contains(out.String(), "local-dev") || !strings.Contains(out.String(), "[Codex]") {
				t.Errorf("rows not shown:\n%s", out.String())
			}
		})
	}
}

func TestLinePrompterPickWithoutTerminalFails(t *testing.T) {
	p := doctor.LinePrompter(strings.NewReader(""), io.Discard, false, false)

	if _, err := p.Pick("Review the differences", pickRows); err == nil {
		t.Error("Pick without a terminal or --yes answered")
	}
}
