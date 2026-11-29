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
	discards   int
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

func (t *fakeTerminal) DiscardInput() error {
	t.discards++
	return nil
}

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
		"y then enter":           {keys: "y\r", def: false, want: true},
		"n then enter":           {keys: "n\r", def: true, want: false},
		"capital y then enter":   {keys: "Y\r", def: false, want: true},
		"the last key counts":    {keys: "yny n\r", def: true, want: false},
		"other keys are ignored": {keys: "x a" + keyDown + "n\r", def: true, want: false},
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
			if got, want := lastLine(out.String()), "Delete it? "+hint+": "+answer; got != want {
				t.Errorf("screen shows %q, want %q", got, want)
			}
		})
	}
}

func lastLine(output string) string {
	line := strings.TrimSuffix(output, "\r\n")
	if _, redrawn, found := strings.CutLast(line, "\r\x1b[K"); found {
		return redrawn
	}
	return line
}

func TestTermConfirmWaitsForEnterAfterYOrN(t *testing.T) {
	for key, shown := range map[string]string{"y": "yes", "n": "no"} {
		t.Run(key, func(t *testing.T) {
			p, term, out := termPrompter(key)

			_, err := p.Confirm("Sure?", false)

			if !errors.Is(err, doctor.ErrNoAnswer) {
				t.Fatalf("%s alone answered: %v", key, err)
			}
			if !strings.Contains(out.String(), "Sure? [y/N]: "+shown) {
				t.Errorf("the pending answer is not shown: %q", out)
			}
			if term.restores != 1 {
				t.Errorf("restore called %d times, want 1", term.restores)
			}
		})
	}
}

func TestTermAnswerAndEnterTypedAheadAnswerExactlyTwoPrompts(t *testing.T) {
	p, term, _ := termPrompter("y\r\r")

	first, err := p.Confirm("Move one?", false)
	if err != nil || !first {
		t.Fatalf("first Confirm = %v, %v", first, err)
	}
	second, err := p.Confirm("Move two?", false)
	if err != nil || second {
		t.Fatalf("second Confirm = %v, %v, want the default", second, err)
	}
	if _, err := p.Confirm("Move three?", false); !errors.Is(err, doctor.ErrNoAnswer) {
		t.Fatalf("a third prompt was answered: %v", err)
	}
	if term.raws != 3 || term.restores != 3 {
		t.Errorf("raw %d, restored %d, want 3 and 3", term.raws, term.restores)
	}
}

func TestTermConfirmRedrawsOnlyTheLastLineOfALongQuestion(t *testing.T) {
	for length := 60; length <= 90; length++ {
		question := strings.Repeat("q", length) + "?"
		p, _, out := termPrompter("y\r")

		if _, err := p.Confirm(question, false); err != nil {
			t.Fatal(err)
		}

		for line := range strings.SplitSeq(out.String(), "\r\n") {
			for redraw := range strings.SplitSeq(line, "\r\x1b[K") {
				if utf8.RuneCountInString(redraw) >= 80 {
					t.Fatalf("question of %d: line too wide: %q", length, redraw)
				}
			}
		}
		if shown := strings.Count(out.String(), "qqqqqqqqqq?"); length < 66 && shown != 3 {
			t.Fatalf("question of %d drawn %d times: %q", length, shown, out)
		}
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

func TestTermListUnderATallHeaderIn80x24(t *testing.T) {
	options := make([]string, 60)
	for i := range options {
		options[i] = fmt.Sprintf("item-%02d", i)
	}
	for name, tc := range map[string]struct{ header, rows int }{
		"header and list fill the screen": {header: 15, rows: 7},
		"header taller than the screen":   {header: 30, rows: 5},
	} {
		t.Run(name, func(t *testing.T) {
			var summary []string
			for i := range tc.header {
				summary = append(summary, fmt.Sprintf("summary line %d", i))
			}
			p, _, out := termPrompter(strings.Repeat(keyDown, 10) + keyEnter)

			at, err := p.Select(strings.Join(summary, "\n"), options, 0)

			if err != nil || at != 10 {
				t.Fatalf("Select = %d, %v, want 10", at, err)
			}
			header := strings.Join(summary, "\r\n") + "\r\n"
			screen, found := strings.CutPrefix(out.String(), header)
			if !found {
				t.Fatalf("header not printed first: %q", out)
			}
			if strings.Contains(screen, "summary line") {
				t.Errorf("header redrawn: %q", screen)
			}
			frames := cursorUp.Split(screen, -1)
			ups := cursorUp.FindAllStringSubmatch(screen, -1)
			for n, frame := range frames[:len(frames)-1] {
				drawn := strings.Count(frame, "\r\n")
				if drawn != tc.rows+1 {
					t.Fatalf("frame %d draws %d lines, want %d options and a hint: %q", n, drawn, tc.rows, frame)
				}
				if up, _ := strconv.Atoi(ups[n][1]); up != drawn {
					t.Fatalf("frame %d: cursor moved up %d lines after drawing %d", n, up, drawn)
				}
				if tc.header+3 <= 24 && tc.header+drawn+1 > 24 {
					t.Fatalf("frame %d pushes the header off the screen: %d lines", n, tc.header+drawn+1)
				}
			}
		})
	}
}

func TestTermNarrowTerminalNeverSplitsARune(t *testing.T) {
	for _, question := range []string{"漢", "漢漢 a漢", "é漢"} {
		term := &fakeTerminal{cols: 2, rows: 24}
		out := &bytes.Buffer{}
		p := doctor.TermPrompter(strings.NewReader("\r\r"), out, term)

		if _, err := p.Confirm(question, true); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Select(question, []string{"漢"}, 0); err != nil {
			t.Fatal(err)
		}

		if !utf8.ValidString(out.String()) {
			t.Errorf("%q: a rune was split: %q", question, out)
		}
		if !strings.Contains(out.String(), "漢") {
			t.Errorf("%q: the rune was dropped: %q", question, out)
		}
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
