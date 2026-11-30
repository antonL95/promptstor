package tui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	enter = "\r"
	down  = "\x1b[B"
	right = "\x1b[C"
	space = " "
	ctrlC = "\x03"
	esc   = "\x1b"

	keyPause = 100 * time.Millisecond
)

var _ doctor.Prompter = (*Prompter)(nil)

type fakeTerm struct {
	discarded int
	err       error
}

func (f *fakeTerm) Size() (int, int, error) { return 80, 24, nil }

func (f *fakeTerm) DiscardInput() error {
	f.discarded++
	return f.err
}

type typed struct {
	keys []string
	done chan struct{}
}

func (r *typed) Read(p []byte) (int, error) {
	if len(r.keys) == 0 {
		<-r.done
		return 0, io.EOF
	}
	time.Sleep(keyPause)
	n := copy(p, r.keys[0])
	r.keys = r.keys[1:]
	return n, nil
}

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func prompter(t *testing.T, vars map[string]string, keys ...string) (*Prompter, *bytes.Buffer) {
	t.Helper()
	in := &typed{keys: keys, done: make(chan struct{})}
	t.Cleanup(func() { close(in.done) })
	out := &bytes.Buffer{}
	return New(in, out, &fakeTerm{}, env(vars)), out
}

func TestSelectReturnsMovedChoice(t *testing.T) {
	p, _ := prompter(t, nil, down, enter)
	got, err := p.Select("Pick one", []string{"a", "b", "c"}, 0)
	if err != nil || got != 1 {
		t.Fatalf("Select = %d, %v; want 1", got, err)
	}
}

func TestSelectStartsOnDefault(t *testing.T) {
	p, _ := prompter(t, nil, enter)
	got, err := p.Select("Pick one", []string{"a", "b", "c"}, 2)
	if err != nil || got != 2 {
		t.Fatalf("Select = %d, %v; want 2", got, err)
	}
}

func TestSelectCtrlCCancels(t *testing.T) {
	p, out := prompter(t, nil, ctrlC)
	_, err := p.Select("Pick one", []string{"a", "b"}, 0)
	if !errors.Is(err, doctor.ErrCancelled) {
		t.Fatalf("err = %v; want ErrCancelled", err)
	}
	if !strings.HasSuffix(out.String(), "cancelled\n") {
		t.Errorf("output ends with %q", tail(out.String()))
	}
}

func TestSelectEscCancels(t *testing.T) {
	p, _ := prompter(t, nil, esc)
	_, err := p.Select("Pick one", []string{"a", "b"}, 0)
	if !errors.Is(err, doctor.ErrCancelled) {
		t.Fatalf("err = %v; want ErrCancelled", err)
	}
}

func TestEscClearsFilterThenCancels(t *testing.T) {
	opts := []string{"a", "b", "c"}
	t.Run("first escape keeps the prompt on its default", func(t *testing.T) {
		p, _ := prompter(t, nil, "/", "b", esc, enter)
		got, err := p.Select("Pick one", opts, 2)
		if err != nil || got != 2 {
			t.Fatalf("Select = %d, %v; want 2", got, err)
		}
	})
	t.Run("second escape cancels", func(t *testing.T) {
		p, _ := prompter(t, nil, "/", "b", esc, esc)
		_, err := p.Select("Pick one", opts, 2)
		if !errors.Is(err, doctor.ErrCancelled) {
			t.Fatalf("err = %v; want ErrCancelled", err)
		}
	})
	t.Run("multi select", func(t *testing.T) {
		p, _ := prompter(t, nil, "/", "b", esc, space, enter)
		got, err := p.MultiSelect("Pick some", opts, nil)
		if err != nil || !slices.Equal(got, []int{0}) {
			t.Fatalf("MultiSelect = %v, %v; want [0]", got, err)
		}
	})
	t.Run("multi select after the filter is set", func(t *testing.T) {
		p, _ := prompter(t, nil, "/", "b", enter, esc, esc)
		_, err := p.MultiSelect("Pick some", opts, nil)
		if !errors.Is(err, doctor.ErrCancelled) {
			t.Fatalf("err = %v; want ErrCancelled", err)
		}
	})
}

func TestMultiSelectTogglesAndAll(t *testing.T) {
	p, _ := prompter(t, nil, space, "a", enter)
	got, err := p.MultiSelect("Pick some", []string{"x", "y", "z"}, []int{0})
	if err != nil || !slices.Equal(got, []int{0, 1, 2}) {
		t.Fatalf("MultiSelect = %v, %v; want [0 1 2]", got, err)
	}
}

func TestMultiSelectStartsAtTheTop(t *testing.T) {
	p, out := prompter(t, nil, space, enter)
	got, err := p.MultiSelect("Pick some", []string{"x", "y", "z"}, []int{2})
	if err != nil || !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("MultiSelect = %v, %v; want [0 2]", got, err)
	}
	if !strings.HasSuffix(out.String(), "✓ Pick some  x, z\n") {
		t.Errorf("output ends with %q", tail(out.String()))
	}
}

func TestMultiSelectTypingTheAllKeyInAFilterTicksNothing(t *testing.T) {
	p, out := prompter(t, nil, "/", "a", enter, enter)
	got, err := p.MultiSelect("Pick some", []string{"alpha", "beta"}, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("MultiSelect = %v, %v; want none", got, err)
	}
	if !strings.HasSuffix(out.String(), "✓ Pick some  none\n") {
		t.Errorf("output ends with %q", tail(out.String()))
	}
}

func TestMultiSelectKeepsEqualLabelsApart(t *testing.T) {
	p, _ := prompter(t, nil, down, space, enter)
	got, err := p.MultiSelect("Pick some", []string{"same", "same"}, nil)
	if err != nil || !slices.Equal(got, []int{1}) {
		t.Fatalf("MultiSelect = %v, %v; want [1]", got, err)
	}
}

func TestMultiSelectKeepsRowsApartThatAreCutToTheSameText(t *testing.T) {
	long := strings.Repeat("x", 100)
	p, _ := prompter(t, nil, down, space, enter)
	got, err := p.MultiSelect("Pick some", []string{long + "1", long + "2"}, nil)
	if err != nil || !slices.Equal(got, []int{1}) {
		t.Fatalf("MultiSelect = %v, %v; want [1]", got, err)
	}
}

func TestCutRowsDoNotRepeatTheirDetail(t *testing.T) {
	p, _ := prompter(t, nil)
	row := strings.Repeat("x", 100) + "\tdetail"
	view := ansi.Strip(firstFrame(p.multiSelectScreen("Title", []string{"a", row}, &[]int{})))
	if strings.Contains(view, "detail") {
		t.Errorf("the cut off detail came back:\n%s", view)
	}
}

func TestConfirmDefault(t *testing.T) {
	for _, def := range []bool{true, false} {
		p, out := prompter(t, nil, enter)
		got, err := p.Confirm("Go on?", def)
		if err != nil || got != def {
			t.Fatalf("Confirm = %v, %v; want %v", got, err, def)
		}
		want := "✓ Go on?  no\n"
		if def {
			want = "✓ Go on?  yes\n"
		}
		if !strings.HasSuffix(out.String(), want) {
			t.Errorf("output ends with %q; want %q", tail(out.String()), want)
		}
	}
}

func TestConfirmWaitsForEnterAfterYOrN(t *testing.T) {
	for _, press := range []string{"y", "Y", "n", "N", "\t"} {
		t.Run(press, func(t *testing.T) {
			p, _ := prompter(t, nil, press, ctrlC)
			got, err := p.Confirm("Sure?", false)
			if !errors.Is(err, doctor.ErrCancelled) {
				t.Fatalf("%s alone answered: %v, %v", press, got, err)
			}
		})
	}
}

func TestConfirmEnterTakesTheStagedAnswer(t *testing.T) {
	cases := []struct {
		name string
		keys []string
		def  bool
		want bool
	}{
		{"y over a default no", []string{"y", enter}, false, true},
		{"n over a default yes", []string{"n", enter}, true, false},
		{"y twice stays yes", []string{"y", "y", enter}, false, true},
		{"n on a default no stays no", []string{"n", enter}, false, false},
		{"the last letter wins", []string{"y", "n", enter}, false, false},
		{"typed in one read", []string{"y\r\r"}, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, _ := prompter(t, nil, c.keys...)
			got, err := p.Confirm("Sure?", c.def)
			if err != nil || got != c.want {
				t.Fatalf("Confirm = %v, %v; want %v", got, err, c.want)
			}
		})
	}
}

func TestAnswerAndEnterTypedAheadAnswerExactlyOnePrompt(t *testing.T) {
	in, typing, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = typing.Close()
		_ = in.Close()
	})
	p := New(in, io.Discard, &fakeTerm{}, env(map[string]string{"NO_COLOR": "1"}))
	press := func(keys string) {
		if _, err := typing.WriteString(keys); err != nil {
			t.Error(err)
		}
	}

	press("y\r\r")
	first, err := p.Confirm("Move one?", false)
	if err != nil || !first {
		t.Fatalf("first Confirm = %v, %v", first, err)
	}
	cancelled := make(chan struct{})
	time.AfterFunc(3*keyPause, func() {
		defer close(cancelled)
		press(ctrlC)
	})
	defer func() { <-cancelled }()
	second, err := p.Confirm("Move two?", true)

	if !errors.Is(err, doctor.ErrCancelled) {
		t.Fatalf("the extra Enter answered the second prompt: %v, %v", second, err)
	}
}

type signalled struct {
	reading chan struct{}
	once    sync.Once
	done    chan struct{}
}

func (r *signalled) Read([]byte) (int, error) {
	r.once.Do(func() { close(r.reading) })
	<-r.done
	return 0, io.EOF
}

const signalRounds = 25

func signalAPrompt(t *testing.T, sig syscall.Signal) error {
	t.Helper()
	return signalDuring(t, sig, func(p *Prompter) error {
		_, err := p.Confirm("Write?", true)
		return err
	})
}

func signalDuring(t *testing.T, sig syscall.Signal, ask func(*Prompter) error) error {
	t.Helper()
	in := &signalled{reading: make(chan struct{}), done: make(chan struct{})}
	t.Cleanup(func() { close(in.done) })
	p := New(in, io.Discard, &fakeTerm{}, env(nil))
	answered := make(chan error, 1)

	go func() { answered <- ask(p) }()
	<-in.reading
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := self.Signal(sig); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-answered:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("the prompt did not end on %v", sig)
		return nil
	}
}

func TestSignalDuringAPromptCancelsAndNamesTheSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			if signal.Ignored(sig) {
				t.Skip("the signal is ignored here")
			}
			for range signalRounds {
				err := signalAPrompt(t, sig)

				var got doctor.Signalled
				if !errors.Is(err, doctor.ErrCancelled) || !errors.As(err, &got) || got.Signal != sig {
					t.Fatalf("err = %v; want a cancel carrying %v", err, sig)
				}
			}
		})
	}
}

func TestInterruptSignalIsAPlainCancel(t *testing.T) {
	if signal.Ignored(syscall.SIGINT) {
		t.Skip("the signal is ignored here")
	}
	for range signalRounds {
		err := signalAPrompt(t, syscall.SIGINT)

		var got doctor.Signalled
		if !errors.Is(err, doctor.ErrCancelled) || errors.As(err, &got) {
			t.Fatalf("err = %v; want a plain cancel", err)
		}
	}
}

func TestKeyCancelsCarryNoSignal(t *testing.T) {
	for name, press := range map[string]string{"ctrl c": ctrlC, "esc": esc} {
		t.Run(name, func(t *testing.T) {
			p, _ := prompter(t, nil, press)
			_, err := p.Confirm("Write?", true)
			var got doctor.Signalled
			if !errors.Is(err, doctor.ErrCancelled) || errors.As(err, &got) {
				t.Fatalf("err = %v; want a plain cancel", err)
			}
		})
	}
}

const (
	backgroundQuery = "\x1b]11;?"
	lightReply      = "\x1b]11;rgb:ffff/ffff/ffff\x07"
	darkReply       = "\x1b]11;rgb:0000/0000/0000\x07"
)

func TestBackgroundIsAskedInsideThePrompt(t *testing.T) {
	for name, c := range map[string]struct {
		reply string
		dark  bool
	}{"light": {lightReply, false}, "dark": {darkReply, true}} {
		t.Run(name, func(t *testing.T) {
			p, out := prompter(t, nil, c.reply, enter)
			p.profile = colorprofile.TrueColor

			if _, err := p.Confirm("Write?", true); err != nil {
				t.Fatal(err)
			}

			if !strings.Contains(out.String(), backgroundQuery) {
				t.Errorf("the prompt never asked for the background: %q", out.String())
			}
			if !p.backgroundKnown || p.dark != c.dark {
				t.Errorf("known %v, dark %v; want true, %v", p.backgroundKnown, p.dark, c.dark)
			}
		})
	}
}

func TestKeysTypedBeforeTheBackgroundReplyAreNotLost(t *testing.T) {
	p, _ := prompter(t, nil, down+enter)
	p.profile = colorprofile.TrueColor
	got, err := p.Select("Pick one", []string{"a", "b"}, 0)
	if err != nil || got != 1 {
		t.Fatalf("Select = %d, %v; want 1", got, err)
	}
}

func TestBackgroundIsNotAskedWhenItCannotMatter(t *testing.T) {
	for name, c := range map[string]struct {
		vars    map[string]string
		profile colorprofile.Profile
	}{
		"COLORFGBG answers": {vars: map[string]string{"COLORFGBG": "0;15"}, profile: colorprofile.TrueColor},
		"no colour":         {profile: colorprofile.ASCII},
	} {
		t.Run(name, func(t *testing.T) {
			p, out := prompter(t, c.vars, enter)
			p.profile = c.profile

			if _, err := p.Confirm("Write?", true); err != nil {
				t.Fatal(err)
			}

			if strings.Contains(out.String(), backgroundQuery) {
				t.Errorf("asked anyway: %q", out.String())
			}
		})
	}
}

func TestBackgroundIsTakenFromTheEnvironment(t *testing.T) {
	cases := []struct {
		colorFGBG string
		known     bool
		dark      bool
	}{
		{"15;0", true, true},
		{"0;15", true, false},
		{"0;default;7", true, false},
		{"7;8", true, true},
		{"", false, true},
		{"15;default", false, true},
		{"0;16", false, true},
		{"nonsense", false, true},
	}
	for _, c := range cases {
		t.Run(c.colorFGBG, func(t *testing.T) {
			p := New(strings.NewReader(""), io.Discard, &fakeTerm{}, env(map[string]string{"COLORFGBG": c.colorFGBG}))
			if p.backgroundKnown != c.known || p.dark != c.dark {
				t.Errorf("known %v, dark %v; want %v, %v", p.backgroundKnown, p.dark, c.known, c.dark)
			}
		})
	}
}

func TestConfirmShowsTheStagedAnswer(t *testing.T) {
	p, _ := prompter(t, nil)
	answer := false
	s := p.confirmScreen("Sure?", &answer)
	firstFrame(s)
	s.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	view := ansi.Strip(s.View().Content)
	for _, want := range []string{"▌ Yes", "y/n + enter answer"} {
		if !strings.Contains(view, want) {
			t.Errorf("view does not show %q:\n%s", want, view)
		}
	}
	if s.form.State != huh.StateNormal {
		t.Errorf("y completed the prompt")
	}
}

func TestPickInlineChoice(t *testing.T) {
	p, out := prompter(t, nil, right, enter, enter)
	rows := []doctor.PickRow{
		{Label: "first", Options: []string{"one", "two"}},
		{Label: "second", Options: []string{"red", "blue"}, Chosen: 1},
	}
	got, err := p.Pick("Which versions?", rows)
	if err != nil || !slices.Equal(got, []int{1, 1}) {
		t.Fatalf("Pick = %v, %v; want [1 1]", got, err)
	}
	if !strings.HasSuffix(out.String(), "✓ Which versions?  first: two, second: blue\n") {
		t.Errorf("output ends with %q", tail(out.String()))
	}
}

func TestPickShowsTheDetailsOfTheFocusedChoice(t *testing.T) {
	p, out := prompter(t, nil, right, enter)
	rows := []doctor.PickRow{{
		Label:   "first",
		Options: []string{"one", "two"},
		Details: []string{"detail of one", "detail of two"},
	}}
	if _, err := p.Pick("Which version?", rows); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ansi.Strip(out.String()), "detail of one") {
		t.Errorf("details of the first choice missing from %q", ansi.Strip(out.String()))
	}
}

func TestSettledLineAfterSelect(t *testing.T) {
	p, out := prompter(t, nil, down, enter)
	if _, err := p.Select("Which one?\nIts version wins.", []string{"alpha", "beta\t2 items"}, 0); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "✓ Which one?  beta\n") {
		t.Errorf("output ends with %q", tail(out.String()))
	}
}

func TestDetailSeparatorShownDimmed(t *testing.T) {
	p, out := prompter(t, nil, down, enter)
	got, err := p.Select("Pick one", []string{"Codex\t48 items", "Claude Code\t52 items"}, 0)
	if err != nil || got != 1 {
		t.Fatalf("Select = %d, %v; want 1", got, err)
	}
	if !strings.Contains(ansi.Strip(out.String()), "Claude Code   52 items") {
		t.Errorf("label and detail not on one row: %q", ansi.Strip(out.String()))
	}

	p.profile = colorprofile.TrueColor
	view := firstFrame(p.selectScreen("Pick one", []string{"Codex\t48 items", "Claude Code\t52 items"}, new(int)))
	dimmed := p.styles().gray.Render("52 items")
	if !strings.Contains(view, dimmed) {
		t.Errorf("view %q does not dim the detail as %q", view, dimmed)
	}
}

func TestCursorRowIsOneBarAcrossTheList(t *testing.T) {
	p, _ := prompter(t, nil)
	at := 0
	view := ansi.Strip(firstFrame(p.selectScreen("Pick one", []string{"a", "b"}, &at)))
	var bar string
	for line := range strings.SplitSeq(view, "\n") {
		if strings.HasPrefix(line, "▌") {
			bar = line
		}
	}
	if len([]rune(bar)) != minBarColumns {
		t.Errorf("cursor row %q is %d columns; want %d", bar, len([]rune(bar)), minBarColumns)
	}
}

func TestShortListsShowEveryOptionUnderALongHeader(t *testing.T) {
	p, _ := prompter(t, nil)
	view := ansi.Strip(firstFrame(p.multiSelectScreen("Title\none\ntwo\nthree", []string{"alpha", "beta"}, &[]int{})))
	for _, want := range []string{"alpha", "beta"} {
		if !strings.Contains(view, want) {
			t.Errorf("view does not show %q:\n%s", want, view)
		}
	}
}

func TestLongListsLeaveOneRowFree(t *testing.T) {
	many := make([]string, 60)
	rows := make([]doctor.PickRow, 20)
	for at := range many {
		many[at] = fmt.Sprintf("item %02d", at)
	}
	for at := range rows {
		rows[at] = doctor.PickRow{Label: many[at], Options: []string{"one", "two"}, Details: []string{"a\nb\nc"}}
	}
	p, _ := prompter(t, nil)
	chosen := make([]int, len(rows))
	screens := map[string]*screen{
		"select":       p.selectScreen("Title\nmore", many, new(int)),
		"multi select": p.multiSelectScreen("Title\nmore", many, &[]int{}),
		"pick":         p.pickScreen("Title\nmore", rows, chosen),
	}
	for name, s := range screens {
		view := ansi.Strip(firstFrame(s))
		if got := strings.Count(view, "\n") + 1; got > 23 {
			t.Errorf("%s is %d rows:\n%s", name, got, view)
		}
		if !strings.Contains(view, "item 00") || !strings.Contains(view, "esc cancel") {
			t.Errorf("%s lost its first row or its help:\n%s", name, view)
		}
	}
}

func TestConfirmHasOneBlankLineAboveItsButtons(t *testing.T) {
	p, _ := prompter(t, nil)
	yes := true
	view := ansi.Strip(firstFrame(p.confirmScreen("Write?\nBacked up first.", &yes)))
	if !strings.Contains(view, "Backed up first.\n\n ▌ Yes") {
		t.Errorf("view:\n%q", view)
	}
}

func TestHelpFollowsTheFilter(t *testing.T) {
	p, _ := prompter(t, nil)
	s := p.multiSelectScreen("Title", []string{"alpha", "beta"}, &[]int{})
	firstFrame(s)
	steps := []struct {
		press tea.KeyPressMsg
		want  []string
	}{
		{tea.KeyPressMsg{Code: '/', Text: "/"}, []string{"enter set filter", "esc clear filter"}},
		{tea.KeyPressMsg{Code: 'b', Text: "b"}, []string{"enter set filter", "esc clear filter"}},
		{tea.KeyPressMsg{Code: tea.KeyEnter}, []string{"space tick", "enter done", "esc clear filter"}},
		{tea.KeyPressMsg{Code: tea.KeyEscape}, []string{"space tick", "esc cancel"}},
	}
	for _, step := range steps {
		s.Update(step.press)
		view := ansi.Strip(s.View().Content)
		for _, want := range step.want {
			if !strings.Contains(view, want) {
				t.Errorf("after %s the help lacks %q:\n%s", step.press, want, view)
			}
		}
	}
}

func TestTitleAndDescriptionSplit(t *testing.T) {
	p, out := prompter(t, nil, enter)
	if _, err := p.MultiSelect("Title"+doctor.TickHint+"\nmore text", []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	shown := ansi.Strip(out.String())
	for _, want := range []string{"Title", "more text", "space tick", "a all", "enter done", "esc cancel"} {
		if !strings.Contains(shown, want) {
			t.Errorf("output does not show %q: %q", want, shown)
		}
	}
	if strings.Contains(shown, doctor.TickHint) {
		t.Errorf("tick hint still shown: %q", shown)
	}
	title, description := splitQuestion("Title" + doctor.TickHint + "\nmore text")
	if title != "Title" || description != "more text" {
		t.Errorf("splitQuestion = %q, %q", title, description)
	}
}

func TestControlCharactersNeverReachTheTerminal(t *testing.T) {
	p, out := prompter(t, nil, enter)
	if _, err := p.Select("Title\x1b]0;owned\x07", []string{"name\x1b]52;c;aGk=\x07\tdetail\x1b]8;;x\x07"}, 0); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"\x07", "\x1b]0;", "\x1b]52;", "\x1b]8;"} {
		if strings.Contains(out.String(), forbidden) {
			t.Errorf("output carries %q", forbidden)
		}
	}
}

func TestNoColorHasNoEscapes(t *testing.T) {
	coloured := regexp.MustCompile(`\x1b\[(?:[0-9:]*;)*(?:3[0-9]|4[0-9]|9[0-7]|10[0-7])(?:[;:][0-9;:]*)?m`)
	run := func(t *testing.T, vars map[string]string) string {
		t.Helper()
		p, out := prompter(t, vars, down, enter)
		p.profile = limitProfile(colorprofile.TrueColor, env(vars))
		if _, err := p.Select("Pick one\nmore", []string{"a\t1 item", "b\t2 items"}, 0); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if shown := run(t, nil); !coloured.MatchString(shown) {
		t.Fatalf("coloured run has no colour, the check proves nothing: %q", shown)
	}
	shown := run(t, map[string]string{"NO_COLOR": "1"})
	if found := coloured.FindString(shown); found != "" {
		t.Errorf("NO_COLOR output carries %q", found)
	}
	if settled := shown[strings.LastIndex(shown, "✓"):]; strings.Contains(settled, "\x1b") {
		t.Errorf("settled line carries an escape: %q", settled)
	}
}

func TestDumbTerminalHasNoColour(t *testing.T) {
	got := limitProfile(colorprofile.TrueColor, env(map[string]string{"TERM": "dumb"}))
	if got != colorprofile.NoTTY {
		t.Errorf("profile = %v; want NoTTY", got)
	}
}

func TestAsksWithoutOptionsAreRefused(t *testing.T) {
	p, _ := prompter(t, nil)
	if _, err := p.Select("Pick one", nil, 0); err == nil {
		t.Error("Select without options gave no error")
	}
	if _, err := p.Pick("Which?", []doctor.PickRow{{Label: "empty"}}); err == nil {
		t.Error("Pick with an empty row gave no error")
	}
	if got, err := p.Pick("Which?", nil); err != nil || got != nil {
		t.Errorf("Pick without rows = %v, %v", got, err)
	}
	if got, err := p.MultiSelect("Which?", nil, nil); err != nil || got != nil {
		t.Errorf("MultiSelect without options = %v, %v", got, err)
	}
}

func TestDiscardInputDelegatesToTheTerminal(t *testing.T) {
	broken := errors.New("broken")
	term := &fakeTerm{err: broken}
	p := New(strings.NewReader(""), io.Discard, term, env(nil))
	if err := p.DiscardInput(); !errors.Is(err, broken) || term.discarded != 1 {
		t.Errorf("DiscardInput = %v after %d calls", err, term.discarded)
	}
}

func TestPillPadsEveryLabelToOneWidth(t *testing.T) {
	colours := paletteFor(true)
	for _, text := range []string{"KEPT", "DETAILS"} {
		if got := ansi.Strip(pill(text, colours.green)); len(got) != pillColumns || !strings.Contains(got, text) {
			t.Errorf("pill(%q) = %q", text, got)
		}
	}
}

func firstFrame(s *screen) string {
	s.Init()
	s.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return s.View().Content
}

func tail(s string) string { return s[max(len(s)-120, 0):] }

func TestSettledLineAfterMultiSelectListsNamesOnly(t *testing.T) {
	p, out := prompter(t, nil, enter)
	opts := []string{"Testing\tall agents; Codex keeps its own", "Reviews\tClaude Code only"}
	if _, err := p.MultiSelect("Rules"+doctor.TickHint, opts, []int{0, 1}); err != nil {
		t.Fatal(err)
	}
	if shown := ansi.Strip(out.String()); !strings.HasSuffix(shown, "✓ Rules  Testing, Reviews\n") {
		t.Errorf("output ends with %q", tail(shown))
	}
}

func TestMultiSelectTitleCountsTheTickedItems(t *testing.T) {
	p, _ := prompter(t, nil)
	s := p.multiSelectScreen("Rules"+doctor.TickHint+"\nmore text", []string{"alpha", "beta", "gamma"}, &[]int{0})
	title := func() string {
		first, _, _ := strings.Cut(ansi.Strip(s.View().Content), "\n")
		return first
	}
	firstFrame(s)
	if got := title(); got != "Rules  1 of 3" {
		t.Errorf("title = %q", got)
	}
	steps := []struct {
		press tea.KeyPressMsg
		want  string
	}{
		{tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, "Rules  0 of 3"},
		{tea.KeyPressMsg{Code: 'a', Text: "a"}, "Rules  3 of 3"},
		{tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, "Rules  2 of 3"},
	}
	for _, step := range steps {
		s.Update(step.press)
		if got := title(); got != step.want {
			t.Errorf("after %s the title is %q, want %q", step.press, got, step.want)
		}
	}
	p.profile = colorprofile.TrueColor
	if dimmed := p.styles().gray.Render("2 of 3"); !strings.Contains(s.View().Content, dimmed) {
		t.Errorf("view %q does not dim the count as %q", s.View().Content, dimmed)
	}
}

func TestMultiSelectCountStaysWhileAFilterIsApplied(t *testing.T) {
	p, _ := prompter(t, nil)
	s := p.multiSelectScreen("Rules", []string{"alpha", "beta"}, &[]int{0, 1})
	firstFrame(s)
	for _, press := range []tea.KeyPressMsg{{Code: '/', Text: "/"}, {Code: 'b', Text: "b"}, {Code: tea.KeyEnter}} {
		s.Update(press)
	}
	first, _, _ := strings.Cut(ansi.Strip(s.View().Content), "\n")
	if !strings.HasPrefix(first, "Rules") || !strings.HasSuffix(first, "  2 of 2") {
		t.Errorf("title = %q", first)
	}
}

func TestMultiSelectRowTextFollowsTick(t *testing.T) {
	const (
		codexTo    = "Codex → all agents"
		codexStays = "stays in Codex only"
		geminiTo   = "Gemini CLI → all agents"
		geminiStay = "stays in Gemini CLI only"
	)
	opts := []string{
		"docs\t" + codexTo + "\t" + codexStays,
		"docs\t" + geminiTo + "\t" + geminiStay,
		"plain\talways this",
	}
	p, _ := prompter(t, nil)
	s := p.multiSelectScreen("Rules", opts, &[]int{0})
	firstFrame(s)
	rows := func() []string {
		var found []string
		for line := range strings.SplitSeq(ansi.Strip(s.View().Content), "\n") {
			if _, row, marked := cutTick(line); marked {
				found = append(found, strings.Join(strings.Fields(row), " "))
			}
		}
		return found
	}
	check := func(after string, want ...string) {
		t.Helper()
		if got := rows(); !slices.Equal(got, want) {
			t.Errorf("after %s the rows are %q, want %q", after, got, want)
		}
	}
	press := func(code rune) { s.Update(tea.KeyPressMsg{Code: code, Text: string(code)}) }

	check("opening", "docs "+codexTo, "docs "+geminiStay, "plain always this")
	press(tea.KeySpace)
	check("unticking", "docs "+codexStays, "docs "+geminiStay, "plain always this")
	press(tea.KeySpace)
	check("reticking", "docs "+codexTo, "docs "+geminiStay, "plain always this")
	press('a')
	check("ticking all", "docs "+codexTo, "docs "+geminiTo, "plain always this")
	press('a')
	check("clearing all", "docs "+codexStays, "docs "+geminiStay, "plain always this")
	s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	press(tea.KeySpace)
	check("ticking the second row", "docs "+codexStays, "docs "+geminiTo, "plain always this")
	press('/')
	press('d')
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	press('a')
	check("ticking all that is filtered", "docs "+codexTo, "docs "+geminiTo)
}

func tickRows(s *screen) []string {
	var found []string
	for line := range strings.SplitSeq(ansi.Strip(s.View().Content), "\n") {
		if _, row, marked := cutTick(line); marked {
			found = append(found, strings.Join(strings.Fields(row), " "))
		}
	}
	return found
}

func TestChangeRowNeverCutsWhereAnItemGoesAtEightyColumns(t *testing.T) {
	opts := []string{
		"Commit style\tClaude Code, Codex, Gemini CLI and opencode → all agents\tstays in Claude Code, Codex, Gemini CLI and opencode only",
		"Testing\tCodex and Claude Code → all agents; Claude Code keeps its own\tstays in Codex and Claude Code only",
		"Permissions from antigr…\tAntigravity, Claude Code and opencode → all agents but Codex\tstays in Antigravity, Claude Code and opencode only",
		"PreToolUse Bash\tClaude Code → all agents but Antigravity, Codex and Gemini CLI; Codex keeps its own\tstays in Claude Code only",
	}
	p, _ := prompter(t, nil)
	s := p.multiSelectScreen("Rules", opts, &[]int{0, 1, 2, 3})
	firstFrame(s)
	check := func(want ...string) {
		t.Helper()
		if got := tickRows(s); !slices.Equal(got, want) {
			t.Errorf("rows\n%q\nwant\n%q", got, want)
		}
		for line := range strings.SplitSeq(ansi.Strip(s.View().Content), "\n") {
			if lipgloss.Width(line) > 80 {
				t.Errorf("a row is wider than the screen: %q", line)
			}
		}
	}

	check(
		"Commit style 4 agents → all agents",
		"Testing → all agents; Claude Code keeps its own",
		"Permissions from antigr… 3 agents → all agents but Codex",
		"PreToolUse Bash 1 agent → all agents but 3; 1 keeps its own",
	)
	s.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	check(
		"Commit style stays in 4 agents only",
		"Testing stays in Codex and Claude Code only",
		"Permissions from antigr… stays in 3 agents only",
		"PreToolUse Bash stays in Claude Code only",
	)
}

func TestPrivateUseCharactersInANameNeverMoveARowsText(t *testing.T) {
	opts := []string{
		"first\tone → all agents\tstays in one only",
		"xy\ttwo → all agents\tstays in two only",
		"p\U00100000q\tthree → all agents\tstays in three only",
	}
	p, _ := prompter(t, nil)
	s := p.multiSelectScreen("Rules", opts, &[]int{0, 1, 2})
	firstFrame(s)
	s.Update(tea.KeyPressMsg{Code: tea.KeyDown})

	want := []string{"first one → all agents", "xy two → all agents", "p�q three → all agents"}
	if got := tickRows(s); !slices.Equal(got, want) {
		t.Errorf("rows\n%q\nwant\n%q", got, want)
	}
}

func cutTick(line string) (before, row string, found bool) {
	for _, mark := range []string{"◉ ", "○ "} {
		if before, row, found = strings.Cut(line, mark); found {
			return before, row, true
		}
	}
	return line, "", false
}

func TestMultiSelectRowTextThatFollowsTheTickIsDimmedAndCut(t *testing.T) {
	long := "stays in " + strings.Repeat("Antigravity, ", 8) + "and opencode only"
	p, _ := prompter(t, nil)
	p.profile = colorprofile.TrueColor
	view := firstFrame(p.multiSelectScreen("Rules", []string{"short\ta\tb", "Testing\tx → all agents\t" + long}, &[]int{}))
	if dimmed := p.styles().gray.Render("stays in"); !strings.Contains(view, strings.TrimSuffix(dimmed, "\x1b[m")) {
		t.Errorf("a live detail is not dimmed:\n%q", view)
	}
	for line := range strings.SplitSeq(ansi.Strip(view), "\n") {
		if lipgloss.Width(line) > 80 {
			t.Errorf("a row is wider than the screen: %q", line)
		}
	}
	for _, r := range view {
		if r >= firstMarker {
			t.Fatalf("a placeholder reached the view:\n%q", view)
		}
	}
}

func TestSettledLineAfterAListThatFollowsTheTickListsNamesOnly(t *testing.T) {
	p, out := prompter(t, nil, space, space, enter)
	opts := []string{"Testing\tCodex → all agents\tstays in Codex only"}
	if _, err := p.MultiSelect("Rules"+doctor.TickHint, opts, []int{0}); err != nil {
		t.Fatal(err)
	}
	if shown := ansi.Strip(out.String()); !strings.HasSuffix(shown, "✓ Rules  Testing\n") {
		t.Errorf("output ends with %q", tail(shown))
	}
}

func TestOnlyMultiSelectTitlesCount(t *testing.T) {
	p, _ := prompter(t, nil)
	view := ansi.Strip(firstFrame(p.selectScreen("Pick one", []string{"a", "b"}, new(int))))
	if strings.Contains(view, " of 2") {
		t.Errorf("a select counts ticks:\n%s", view)
	}
}

func TestACutRowStillDimsItsDetail(t *testing.T) {
	p, _ := prompter(t, nil)
	p.profile = colorprofile.TrueColor
	detail := "all agents but " + strings.Repeat("Antigravity, ", 8) + "and opencode"
	view := firstFrame(p.multiSelectScreen("Rules", []string{"short\tx", "Testing\t" + detail}, &[]int{}))
	if dimmed := p.styles().gray.Render("all agents but"); !strings.Contains(view, strings.TrimSuffix(dimmed, "\x1b[m")) {
		t.Errorf("a cut detail is not dimmed:\n%q", view)
	}
}
