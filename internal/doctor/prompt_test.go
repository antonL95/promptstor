package doctor_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
)

var detailedOptions = []string{"Codex" + doctor.DetailSep + "48 items", "Claude Code" + doctor.DetailSep + "52 items"}

func TestLinePrompterShowsDetailInParens(t *testing.T) {
	cases := map[string]struct {
		input string
		want  int
	}{
		"number":                    {input: "2\n", want: 1},
		"the label alone":           {input: "claude code\n", want: 1},
		"the label with its detail": {input: "Claude Code (52 items)\n", want: 1},
		"enter keeps the default":   {input: "\n", want: 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			p := doctor.LinePrompter(strings.NewReader(tc.input), &out, true, false)

			at, err := p.Select("Which?", detailedOptions, 0)

			if err != nil || at != tc.want {
				t.Errorf("Select = %d, %v, want %d\n%s", at, err, tc.want, out.String())
			}
			if want := "Which?\n  1) Codex (48 items)\n  2) Claude Code (52 items)\nchoose [1]: "; out.String() != want {
				t.Errorf("output %q, want %q", out.String(), want)
			}
		})
	}
}

func TestLinePrompterShowsDetailInParensWithYes(t *testing.T) {
	var out strings.Builder
	p := doctor.LinePrompter(strings.NewReader(""), &out, false, true)

	if _, err := p.Select("Which?", detailedOptions, 1); err != nil {
		t.Fatal(err)
	}
	picked, err := p.MultiSelect("Which ones?", detailedOptions, []int{0, 1})

	if err != nil || !slices.Equal(picked, []int{0, 1}) {
		t.Fatalf("MultiSelect = %v, %v", picked, err)
	}
	for _, want := range []string{"Which?: Claude Code (52 items) (--yes)\n", "Which ones?: Codex (48 items), Claude Code (52 items) (--yes)\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), doctor.DetailSep) {
		t.Errorf("the separator reached the output: %q", out.String())
	}
}
