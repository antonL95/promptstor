package doctor_test

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	keyRight = "\x1b[C"
	keyLeft  = "\x1b[D"
)

var pickRows = []doctor.PickRow{
	{Label: "local-dev", Options: []string{"Codex", "Claude Code", "Gemini CLI"}, Chosen: 0, Details: []string{"-codex line\n", "-claude line\n", "-gemini line\n"}},
	{Label: "testing", Options: []string{"Codex", "Claude Code"}, Chosen: 1, Details: []string{"-codex testing\n", "-claude testing\n"}},
}

func TestTermPickSwitchesWithLeftAndRight(t *testing.T) {
	cases := map[string]struct {
		keys string
		want []int
	}{
		"enter keeps the chosen":       {keys: keyEnter, want: []int{0, 1}},
		"right then down then left":    {keys: keyRight + keyDown + keyLeft + keyEnter, want: []int{1, 0}},
		"left stops at the first":      {keys: keyLeft + keyLeft + keyEnter, want: []int{0, 1}},
		"right stops at the last":      {keys: strings.Repeat(keyRight, 5) + keyEnter, want: []int{2, 1}},
		"down stops at the last row":   {keys: keyDown + keyDown + keyRight + keyEnter, want: []int{0, 1}},
		"up and down move the cursor":  {keys: keyDown + keyUp + keyRight + keyEnter, want: []int{1, 1}},
		"other keys leave rows alone":  {keys: "x a y n " + keyEnter, want: []int{0, 1}},
		"application cursor keys work": {keys: "\x1bOC" + keyEnter, want: []int{1, 1}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p, term, out := termPrompter(tc.keys)

			got, err := p.Pick("Review the differences", pickRows)

			if err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("Pick = %v, %v, want %v\n%q", got, err, tc.want, out)
			}
			if term.raws != 1 || term.restores != 1 {
				t.Errorf("raw %d, restored %d", term.raws, term.restores)
			}
		})
	}
}

func TestTermPickShowsTheChosenVersionAndItsDetail(t *testing.T) {
	p, _, out := termPrompter(keyRight + keyEnter)

	if _, err := p.Pick("Review the differences", pickRows); err != nil {
		t.Fatal(err)
	}

	screen := out.String()
	for _, want := range []string{"< Codex >", "< Claude Code >", "-codex line", "-claude line"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%q", want, screen)
		}
	}
	if strings.Contains(screen, "-gemini line") || strings.Contains(screen, "-codex testing") {
		t.Errorf("screen shows the detail of a row or version that was never highlighted:\n%q", screen)
	}
}

func TestTermPickCancels(t *testing.T) {
	for name, keys := range map[string]string{"ctrl c": keyCtrlC, "esc": keyEsc} {
		t.Run(name, func(t *testing.T) {
			p, term, _ := termPrompter(keyRight + keys)

			_, err := p.Pick("Review the differences", pickRows)

			if !errors.Is(err, doctor.ErrCancelled) || term.restores != 1 {
				t.Errorf("error %v, restores %d", err, term.restores)
			}
		})
	}
}

func TestTermDiscardInputDropsTypedAheadKeys(t *testing.T) {
	term := newFakeTerminal()
	in := &splitReader{parts: []string{keyEnter + keyEnter, keyDown + keyEnter}}
	p := doctor.TermPrompter(in, io.Discard, term)

	if _, err := p.Select("First?", threeOptions, 0); err != nil {
		t.Fatal(err)
	}
	if err := p.(interface{ DiscardInput() error }).DiscardInput(); err != nil {
		t.Fatal(err)
	}
	at, err := p.Select("Second?", threeOptions, 0)

	if err != nil || at != 1 {
		t.Errorf("Select after discarding = %d, %v, want 1 from the keys typed later", at, err)
	}
	if term.discards != 1 {
		t.Errorf("terminal input flushed %d times, want 1", term.discards)
	}
}

type splitReader struct{ parts []string }

func (r *splitReader) Read(b []byte) (int, error) {
	if len(r.parts) == 0 {
		return 0, io.EOF
	}
	n := copy(b, r.parts[0])
	r.parts = r.parts[1:]
	return n, nil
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
