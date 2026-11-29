package doctor_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	keyUp    = "\x1b[A"
	keyDown  = "\x1b[B"
	keyEnter = "\r"
	keyCtrlC = "\x03"
	keyEsc   = "\x1b"
)

type fakeTerminal struct {
	cols, rows int
	raws       int
	restores   int
	rawErr     error
	restoreErr error
}

func (t *fakeTerminal) MakeRaw() (func() error, error) {
	if t.rawErr != nil {
		return nil, t.rawErr
	}
	t.raws++
	return func() error {
		t.restores++
		return t.restoreErr
	}, nil
}

func (t *fakeTerminal) Size() (int, int, error) { return t.cols, t.rows, nil }

func newFakeTerminal() *fakeTerminal { return &fakeTerminal{cols: 80, rows: 24} }

func termPrompter(keys string) (doctor.Prompter, *fakeTerminal, *bytes.Buffer) {
	term := newFakeTerminal()
	out := &bytes.Buffer{}
	return doctor.TermPrompter(strings.NewReader(keys), out, term), term, out
}

var threeOptions = []string{"alpha", "beta", "gamma"}

func TestTermSelectMovesWithArrowsAndChoosesWithEnter(t *testing.T) {
	p, term, out := termPrompter("\x1b[B\x1b[B\r")

	at, err := p.Select("Which?", threeOptions, 0)

	if err != nil || at != 2 {
		t.Fatalf("Select = %d, %v, want 2\n%q", at, err, out)
	}
	if term.raws != 1 || term.restores != 1 {
		t.Errorf("raw %d, restored %d, want 1 and 1", term.raws, term.restores)
	}
	if !strings.HasSuffix(out.String(), "> gamma\r\n") {
		t.Errorf("the answer is not left on screen: %q", out)
	}
}

func TestTermSelectKeys(t *testing.T) {
	cases := map[string]struct {
		keys string
		def  int
		want int
	}{
		"enter takes the default":     {keys: keyEnter, def: 1, want: 1},
		"up stops at the top":         {keys: keyUp + keyUp + keyEnter, def: 1, want: 0},
		"down stops at the bottom":    {keys: strings.Repeat(keyDown, 9) + keyEnter, want: 2},
		"application cursor keys":     {keys: "\x1bOB\x1bOB\x1bOA\r", want: 1},
		"other keys are ignored":      {keys: "x \x1b[C\x1b[3~a y n\x1b[B\r", want: 1},
		"line feed chooses":           {keys: keyDown + "\n", want: 1},
		"default outside the options": {keys: keyEnter, def: 7, want: 2},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p, _, out := termPrompter(tc.keys)

			at, err := p.Select("Which?", threeOptions, tc.def)

			if err != nil || at != tc.want {
				t.Errorf("Select = %d, %v, want %d\n%q", at, err, tc.want, out)
			}
		})
	}
}

func TestTermSelectReadsAnArrowSplitAcrossReads(t *testing.T) {
	in := io.MultiReader(strings.NewReader("\x1b["), strings.NewReader("B\r"))
	p := doctor.TermPrompter(in, io.Discard, newFakeTerminal())

	at, err := p.Select("Which?", threeOptions, 0)

	if err != nil || at != 1 {
		t.Fatalf("Select = %d, %v, want 1", at, err)
	}
}

func TestTermReadsAnArrowCutByTheReadBuffer(t *testing.T) {
	for padding := 252; padding <= 257; padding++ {
		p, _, _ := termPrompter(strings.Repeat("x", padding) + keyDown + keyEnter)

		at, err := p.Select("Which?", threeOptions, 0)

		if err != nil || at != 1 {
			t.Errorf("%d bytes before the arrow: Select = %d, %v, want 1", padding, at, err)
		}
	}
}

func TestTermMultiSelectTogglesWithSpaceAndAll(t *testing.T) {
	cases := map[string]struct {
		keys string
		defs []int
		want []int
	}{
		"space ticks then a toggles all": {keys: " \x1b[B a\r", want: []int{0, 1, 2}},
		"space ticks":                    {keys: " " + keyDown + keyDown + " " + keyEnter, want: []int{0, 2}},
		"space unticks a default":        {keys: " " + keyEnter, defs: []int{0, 1}, want: []int{1}},
		"a ticks all":                    {keys: "a\r", defs: []int{1}, want: []int{0, 1, 2}},
		"a twice unticks all":            {keys: "aa\r", want: nil},
		"enter keeps the defaults":       {keys: keyEnter, defs: []int{2, 0}, want: []int{0, 2}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p, _, out := termPrompter(tc.keys)

			picked, err := p.MultiSelect("Which?", threeOptions, tc.defs)

			if err != nil || !slices.Equal(picked, tc.want) {
				t.Errorf("MultiSelect = %v, %v, want %v\n%q", picked, err, tc.want, out)
			}
		})
	}
}

func TestTermMultiSelectShowsTicks(t *testing.T) {
	p, _, out := termPrompter(keyEnter)

	if _, err := p.MultiSelect("Which?", threeOptions, []int{1}); err != nil {
		t.Fatal(err)
	}

	for _, line := range []string{"> [ ] alpha\r\n", "  [x] beta\r\n", "  [ ] gamma\r\n", "> beta\r\n"} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("output lacks %q:\n%q", line, out)
		}
	}
}

func TestTermConfirmTakesDefaultOnEnter(t *testing.T) {
	cases := map[string]struct {
		keys string
		def  bool
		want bool
	}{
		"enter takes yes":        {keys: keyEnter, def: true, want: true},
		"enter takes no":         {keys: keyEnter, def: false, want: false},
		"y answers yes":          {keys: "y", def: false, want: true},
		"n answers no":           {keys: "n", def: true, want: false},
		"capital y answers yes":  {keys: "Y", def: false, want: true},
		"other keys are ignored": {keys: "x a" + keyDown + "n", def: true, want: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p, _, out := termPrompter(tc.keys)

			ok, err := p.Confirm("Delete it?", tc.def)

			if err != nil || ok != tc.want {
				t.Errorf("Confirm = %v, %v, want %v\n%q", ok, err, tc.want, out)
			}
			hint, answer := "[y/N]", "no"
			if tc.def {
				hint = "[Y/n]"
			}
			if tc.want {
				answer = "yes"
			}
			if want := "Delete it? " + hint + ": " + answer + "\r\n"; out.String() != want {
				t.Errorf("output %q, want %q", out, want)
			}
		})
	}
}

func TestTermKeysTypedAheadAnswerTheNextPrompt(t *testing.T) {
	p, term, _ := termPrompter("y" + keyDown + keyEnter)

	ok, err := p.Confirm("Sure?", false)
	if err != nil || !ok {
		t.Fatalf("Confirm = %v, %v", ok, err)
	}
	at, err := p.Select("Which?", threeOptions, 0)
	if err != nil || at != 1 {
		t.Fatalf("Select = %d, %v, want 1", at, err)
	}
	if term.raws != 2 || term.restores != 2 {
		t.Errorf("raw %d, restored %d, want 2 and 2", term.raws, term.restores)
	}
}

func termPrompts() map[string]func(doctor.Prompter) error {
	return map[string]func(doctor.Prompter) error{
		"select": func(p doctor.Prompter) error {
			_, err := p.Select("Which?", threeOptions, 0)
			return err
		},
		"multi select": func(p doctor.Prompter) error {
			_, err := p.MultiSelect("Which?", threeOptions, []int{0})
			return err
		},
		"confirm": func(p doctor.Prompter) error {
			_, err := p.Confirm("Sure?", true)
			return err
		},
	}
}

func TestTermCtrlCRestoresTerminalAndCancels(t *testing.T) {
	for name, ask := range termPrompts() {
		for key, keys := range map[string]string{"ctrl c": keyCtrlC, "esc": keyEsc, "esc twice": keyEsc + keyEsc} {
			t.Run(name+" "+key, func(t *testing.T) {
				p, term, out := termPrompter(keys + keyEnter)

				err := ask(p)

				if !errors.Is(err, doctor.ErrCancelled) {
					t.Fatalf("error %v, want ErrCancelled", err)
				}
				if term.restores != 1 {
					t.Errorf("restore called %d times, want 1", term.restores)
				}
				if !strings.HasSuffix(out.String(), "cancelled\r\n") {
					t.Errorf("output %q", out)
				}
			})
		}
	}
}

func TestTermEndOfInputRestoresTerminalAndGivesNoAnswer(t *testing.T) {
	for name, ask := range termPrompts() {
		t.Run(name, func(t *testing.T) {
			p, term, _ := termPrompter("")

			err := ask(p)

			if !errors.Is(err, doctor.ErrNoAnswer) {
				t.Fatalf("error %v, want ErrNoAnswer", err)
			}
			if term.restores != 1 {
				t.Errorf("restore called %d times, want 1", term.restores)
			}
		})
	}
}

type panickingReader struct{}

func (panickingReader) Read([]byte) (int, error) { panic("boom") }

func TestTermPanicRestoresTerminal(t *testing.T) {
	for name, ask := range termPrompts() {
		t.Run(name, func(t *testing.T) {
			term := newFakeTerminal()
			p := doctor.TermPrompter(panickingReader{}, io.Discard, term)
			defer func() {
				if recover() == nil {
					t.Error("the panic was swallowed")
				}
				if term.restores != 1 {
					t.Errorf("restore called %d times, want 1", term.restores)
				}
			}()

			_ = ask(p)
		})
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestTermGivesNoAnswerWhenTheQuestionCannotBeShown(t *testing.T) {
	for name, ask := range termPrompts() {
		t.Run(name, func(t *testing.T) {
			term := newFakeTerminal()
			p := doctor.TermPrompter(strings.NewReader("y\r"), brokenWriter{}, term)

			err := ask(p)

			if err == nil || !strings.Contains(err.Error(), "broken pipe") {
				t.Fatalf("error %v, want the write error", err)
			}
			if term.restores != 1 {
				t.Errorf("restore called %d times, want 1", term.restores)
			}
		})
	}
}

func TestTermReportsTerminalFailures(t *testing.T) {
	for name, term := range map[string]*fakeTerminal{
		"raw mode": {rawErr: errors.New("not a tty")},
		"restore":  {restoreErr: errors.New("not a tty")},
	} {
		t.Run(name, func(t *testing.T) {
			p := doctor.TermPrompter(strings.NewReader(keyEnter), io.Discard, term)

			_, err := p.Confirm("Sure?", true)

			if err == nil || !strings.Contains(err.Error(), "not a tty") {
				t.Fatalf("error %v", err)
			}
		})
	}
}

func TestTermSelectWithoutOptionsFails(t *testing.T) {
	p, _, _ := termPrompter(keyEnter)

	if _, err := p.Select("Which?", nil, 0); err == nil {
		t.Fatal("no error for an empty list")
	}
}

var cursorUp = regexp.MustCompile(`\x1b\[(\d+)A\x1b\[J`)

func TestTermListScrollsAndTruncatesIn80x24(t *testing.T) {
	options := make([]string, 60)
	for i := range options {
		options[i] = fmt.Sprintf("item-%02d-%s", i, strings.Repeat("long-name-", 12))
	}
	var visits []int
	for i := range options {
		visits = append(visits, i)
	}
	for i := len(options) - 2; i >= 0; i-- {
		visits = append(visits, i)
	}
	keys := strings.Repeat(keyDown, 59) + strings.Repeat(keyUp, 59) + keyEnter

	for name, ask := range map[string]func(doctor.Prompter) error{
		"select": func(p doctor.Prompter) error {
			_, err := p.Select("Which?", options, 0)
			return err
		},
		"multi select": func(p doctor.Prompter) error {
			_, err := p.MultiSelect("Which?", options, []int{3})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, _, out := termPrompter(keys)

			if err := ask(p); err != nil {
				t.Fatal(err)
			}

			screen, found := strings.CutPrefix(out.String(), "Which?\r\n")
			if !found {
				t.Fatalf("header missing: %q", out.String()[:80])
			}
			frames := cursorUp.Split(screen, -1)
			ups := cursorUp.FindAllStringSubmatch(screen, -1)
			if len(frames) != len(visits)+1 {
				t.Fatalf("%d frames, want %d", len(frames), len(visits)+1)
			}
			for n, frame := range frames[:len(visits)] {
				lines := strings.Split(strings.TrimSuffix(frame, "\r\n"), "\r\n")
				if len(lines) > 22 {
					t.Fatalf("frame %d has %d lines, too tall for the header and 24 rows", n, len(lines))
				}
				if up, _ := strconv.Atoi(ups[n][1]); up != len(lines) {
					t.Fatalf("frame %d: cursor moved up %d lines after drawing %d", n, up, len(lines))
				}
				for _, line := range lines {
					if utf8.RuneCountInString(line) >= 80 || strings.ContainsAny(line, "\n\r\x1b") {
						t.Fatalf("frame %d: line too wide or not plain: %q", n, line)
					}
				}
				want := fmt.Sprintf("item-%02d-", visits[n])
				at := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "> ") })
				if at < 0 || !strings.Contains(lines[at], want) || !strings.HasSuffix(lines[at], "…") {
					t.Fatalf("frame %d does not highlight a truncated %s:\n%s", n, want, strings.Join(lines, "\n"))
				}
				if position := fmt.Sprintf("%d/60", visits[n]+1); !strings.HasPrefix(lines[len(lines)-1], position) {
					t.Fatalf("frame %d: last line %q lacks %s", n, lines[len(lines)-1], position)
				}
			}
			if last := frames[len(frames)-1]; utf8.RuneCountInString(strings.TrimSuffix(last, "\r\n")) >= 80 {
				t.Errorf("answer line too wide: %q", last)
			}
		})
	}
}

func TestTermCountsWideRunesAsTwoColumns(t *testing.T) {
	p, _, out := termPrompter(keyEnter)

	if _, err := p.Select("Which?", []string{strings.Repeat("漢", 60)}, 0); err != nil {
		t.Fatal(err)
	}

	for line := range strings.SplitSeq(out.String(), "\r\n") {
		if wide := strings.Count(line, "漢"); wide > 38 {
			t.Errorf("line holds %d wide runes: %q", wide, line)
		}
	}
}

func TestTermWrapsALongQuestionWithoutDroppingText(t *testing.T) {
	path := "/synthetic/" + strings.Repeat("deeply-nested/", 12) + "rules.md"
	question := "Summary\n\n  Share with every agent " + strings.Repeat("rules ", 30) + "\nDelete " + path + "?"
	p, _, out := termPrompter(keyEnter)

	if _, err := p.Select(question, threeOptions, 0); err != nil {
		t.Fatal(err)
	}

	header, _, found := strings.Cut(out.String(), "> alpha")
	if !found {
		t.Fatalf("options missing: %q", out)
	}
	if !strings.HasPrefix(header, "Summary\r\n\r\n  Share with every agent rules") {
		t.Errorf("lines of the header are lost: %q", header)
	}
	for line := range strings.SplitSeq(header, "\r\n") {
		if utf8.RuneCountInString(line) >= 80 {
			t.Errorf("header line too wide: %q", line)
		}
	}
	squeezed := strings.NewReplacer("\r\n", "", " ", "")
	if !strings.Contains(squeezed.Replace(header), squeezed.Replace("Delete "+path+"?")) {
		t.Errorf("the path was cut: %q", header)
	}
	if strings.Count(header, "rules ")+strings.Count(header, "rules\r\n") < 30 {
		t.Errorf("words were dropped: %q", header)
	}
}

func TestTermNeverPrintsControlCharactersFromNames(t *testing.T) {
	p, _, out := termPrompter(keyEnter)

	if _, err := p.Select("Share \x1b]0;title\x07?", []string{"bad\x1b[2Jname\nsecond\tline"}, 0); err != nil {
		t.Fatal(err)
	}

	for _, unwanted := range []string{"\x1b]", "\x07", "\x1b[2J", "\t", "name\nsecond"} {
		if strings.Contains(out.String(), unwanted) {
			t.Errorf("output holds %q: %q", unwanted, out)
		}
	}
}
