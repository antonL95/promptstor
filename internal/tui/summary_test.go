package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/testenv"
)

var summaryActions = []string{"Apply", "Change what is shared", "Review the 2 differences", "Cancel"}

func maintainerView() doctor.SummaryView {
	return doctor.SummaryView{
		Title: "Here is what PromptStor will do",
		Rows: []doctor.SummaryRow{
			{Group: doctor.GroupShared, Value: "19 rules, 16 skills, 1 deny"},
			{Group: doctor.GroupKept, Value: "1 permission, 8 MCP servers, 3 hooks"},
			{Group: doctor.GroupDifferent, Value: "2 items, Claude Code's version replaces the others"},
			{Group: doctor.GroupLeftAlone, Value: "97 items in files managed elsewhere (symlinks)"},
		},
		Notes: []string{
			"Antigravity: enforces 1 deny only partly.",
			"Codex: cannot enforce 1 deny, cannot use 3 commands, keeps its own copy of 4",
			"  items.",
			"Gemini CLI: enforces 1 deny only partly.",
			"and 2 more, see promptstor status",
			"2 files replaced, 3 rules moved into the managed section.",
		},
		Also: []string{
			"Also: edit guards on, PromptStor MCP server added to every agent.",
			"Everything is backed up first. Undo with one command.",
		},
	}
}

type sizedTerm struct {
	fakeTerm
	cols, rows int
}

func (s *sizedTerm) Size() (int, int, error) { return s.cols, s.rows, nil }

func sized(t *testing.T, cols, rows int, vars map[string]string, keys ...string) (*Prompter, *watched) {
	t.Helper()
	in := &typed{keys: keys, done: make(chan struct{})}
	t.Cleanup(func() { close(in.done) })
	out := watchFor("")
	return New(in, out, &sizedTerm{cols: cols, rows: rows}, env(vars)), out
}

func summaryFrame(t *testing.T, p *Prompter, v doctor.SummaryView, actions []string) string {
	t.Helper()
	at := 0
	s, _ := p.summaryScreen(v, actions, &at)
	s.Init()
	cols, rows := p.size()
	s.Update(tea.WindowSizeMsg{Width: cols, Height: rows})
	return s.View().Content
}

func lines(s string) []string { return strings.Split(strings.TrimRight(s, "\n"), "\n") }

func fitsWidth(t *testing.T, view string, width int) {
	t.Helper()
	for _, line := range lines(view) {
		if got := lipgloss.Width(line); got > width {
			t.Errorf("line is %d columns, want at most %d: %q", got, width, line)
		}
	}
}

func TestStyledSummaryGolden(t *testing.T) {
	for _, width := range []int{80, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			p, _ := sized(t, width, 24, map[string]string{"NO_COLOR": "1"})
			view := ansi.Strip(summaryFrame(t, p, maintainerView(), summaryActions))

			testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("summary-%d.txt", width)), []byte(view+"\n"))
		})
		t.Run(fmt.Sprintf("%d ansi", width), func(t *testing.T) {
			p, _ := sized(t, width, 24, map[string]string{"COLORFGBG": "15;0"})
			p.profile = colorprofile.TrueColor
			view := summaryFrame(t, p, maintainerView(), summaryActions)

			testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("summary-%d-ansi.txt", width)), []byte(view+"\n"))
		})
	}
}

func TestStyledSummaryColoursWhatMatters(t *testing.T) {
	p, _ := sized(t, 80, 24, map[string]string{"COLORFGBG": "15;0"})
	p.profile = colorprofile.TrueColor
	view := summaryFrame(t, p, maintainerView(), summaryActions)
	st := p.styles()
	plain := lipgloss.NewStyle()
	for what, want := range map[string]string{
		"the SHARED pill":     pill("SHARED", st.green),
		"the KEPT pill":       pill("KEPT", st.indigo),
		"the DIFFERS pill":    pill("DIFFERS", st.yellow),
		"the SKIPPED pill":    pill("SKIPPED", st.gray.GetForeground()),
		"a shared count":      plain.Foreground(st.green).Bold(true).Render("19"),
		"a differing count":   plain.Foreground(st.yellow).Bold(true).Render("2"),
		"the note mark":       plain.Foreground(st.yellow).Render("!"),
		"the dim also line":   st.gray.Render("  Everything is backed up first. Undo with one command."),
		"the dim skipped row": st.gray.Render("97 items in files managed elsewhere (symlinks)"),
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %s %q:\n%q", what, want, view)
		}
	}
	if kept := plain.Foreground(st.green).Bold(true).Render("8"); strings.Contains(view, kept) {
		t.Errorf("a kept count is coloured:\n%q", view)
	}
}

func TestStyledSummaryShowsTheOnlyAgentSentence(t *testing.T) {
	p, _ := sized(t, 80, 24, nil)
	v := doctor.SummaryView{Title: "Title", Only: "Only Codex was found, so nothing is shared yet.", Also: []string{"Also."}}

	view := ansi.Strip(summaryFrame(t, p, v, []string{"Apply", "Cancel"}))

	if !strings.Contains(view, "Title\n  Only Codex was found, so nothing is shared yet.\n  Also.\n\n▌ Apply") {
		t.Errorf("view:\n%s", view)
	}
}

func TestStyledSummaryFits80x24(t *testing.T) {
	const (
		helped    = "esc cancel"
		everyNote = "Antigravity: enforces"
		oneNote   = "! and 6 more, see promptstor status"
		bordered  = "╭"
	)
	cases := []struct {
		name   string
		rows   int
		shown  []string
		hidden []string
	}{
		{"everything", 24, []string{helped, everyNote, bordered}, []string{oneNote}},
		{"the help line goes first", 22, []string{everyNote, bordered}, []string{helped, oneNote}},
		{"then the notes collapse", 18, []string{oneNote, bordered}, []string{helped, everyNote}},
		{"then the border goes", 15, []string{oneNote}, []string{helped, everyNote, bordered}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, _ := sized(t, 80, c.rows, nil)

			view := ansi.Strip(summaryFrame(t, p, maintainerView(), summaryActions))

			if got := len(lines(view)); got > c.rows-1 {
				t.Errorf("%d rows, want at most %d:\n%s", got, c.rows-1, view)
			}
			for _, want := range append(slices.Clone(c.shown), "Apply", "Cancel", "SHARED", "Undo with one command.") {
				if !strings.Contains(view, want) {
					t.Errorf("view lacks %q:\n%s", want, view)
				}
			}
			for _, unwanted := range c.hidden {
				if strings.Contains(view, unwanted) {
					t.Errorf("view shows %q:\n%s", unwanted, view)
				}
			}
		})
	}
}

func TestCollapsedNotesStayInTheScrollback(t *testing.T) {
	p, out := sized(t, 80, 18, map[string]string{"NO_COLOR": "1"}, enter)

	if _, err := p.Summary(maintainerView(), summaryActions, 0); err != nil {
		t.Fatal(err)
	}

	shown := ansi.Strip(out.String())
	full := strings.Index(shown, "! Antigravity: enforces 1 deny only partly.")
	collapsed := strings.Index(shown, "! and 6 more, see promptstor status")
	if full < 0 || collapsed < 0 || full > collapsed {
		t.Errorf("an agent the first run acknowledges for was never shown:\n%s", shown)
	}
}

func TestNotesThatCannotCollapseAreNotRepeated(t *testing.T) {
	p, _ := sized(t, 80, 14, nil)
	v := maintainerView()
	v.Notes = []string{"Codex: cannot use 1 command."}
	at := 0

	s, above := p.summaryScreen(v, summaryActions, &at)

	if s.header == nil || above != "" {
		t.Errorf("header drawn %v, printed above:\n%s", s.header != nil, above)
	}
}

func TestSummaryTooTallForTheTerminalIsPrinted(t *testing.T) {
	p, out := sized(t, 80, 8, map[string]string{"NO_COLOR": "1"}, enter)

	if _, err := p.Summary(maintainerView(), summaryActions, 0); err != nil {
		t.Fatal(err)
	}

	shown := ansi.Strip(out.String())
	for _, want := range []string{"SHARED", "! Antigravity: enforces", "Undo with one command.", "▌ Apply"} {
		if !strings.Contains(shown, want) {
			t.Errorf("output lacks %q:\n%s", want, shown)
		}
	}
}

func TestStyledSummaryWidth60(t *testing.T) {
	p, _ := sized(t, 60, 60, nil)

	view := summaryFrame(t, p, maintainerView(), summaryActions)

	fitsWidth(t, view, 60)
	joined := strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(view), "│", " ")), " ")
	for _, want := range []string{"Claude Code's version replaces the others", "keeps its own copy of 4 items.", "(symlinks)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q:\n%s", want, ansi.Strip(view))
		}
	}
}

func TestSummaryReturnsTheChosenAction(t *testing.T) {
	p, out := sized(t, 80, 24, map[string]string{"NO_COLOR": "1"}, down, enter)

	got, err := p.Summary(maintainerView(), summaryActions, 0)

	if err != nil || got != 1 {
		t.Fatalf("Summary = %d, %v; want 1", got, err)
	}
	if !strings.HasSuffix(out.String(), "✓ Here is what PromptStor will do  Change what is shared\n") {
		t.Errorf("output ends with %q", tail(out.String()))
	}
}

func TestSummaryStartsOnTheDefault(t *testing.T) {
	p, _ := sized(t, 80, 24, nil, enter)

	got, err := p.Summary(maintainerView(), summaryActions, 2)

	if err != nil || got != 2 {
		t.Fatalf("Summary = %d, %v; want 2", got, err)
	}
}

func TestSummaryCancels(t *testing.T) {
	for name, press := range map[string]string{"ctrl c": ctrlC, "esc": esc} {
		t.Run(name, func(t *testing.T) {
			p, out := sized(t, 80, 24, nil, press)

			_, err := p.Summary(maintainerView(), summaryActions, 0)

			var signalled doctor.Signalled
			if !errors.Is(err, doctor.ErrCancelled) || errors.As(err, &signalled) {
				t.Fatalf("err = %v; want a plain cancel", err)
			}
			if !strings.HasSuffix(ansi.Strip(out.String()), "cancelled\n") {
				t.Errorf("output ends with %q", tail(out.String()))
			}
		})
	}
}

func TestSignalAtTheSummaryNamesTheSignal(t *testing.T) {
	err := signalDuring(t, syscall.SIGTERM, func(p *Prompter) error {
		_, err := p.Summary(maintainerView(), summaryActions, 0)
		return err
	})

	var got doctor.Signalled
	if !errors.Is(err, doctor.ErrCancelled) || !errors.As(err, &got) || got.Signal != syscall.SIGTERM {
		t.Fatalf("err = %v; want a cancel carrying SIGTERM", err)
	}
}

func TestDryRunSummaryPrintsWithoutActions(t *testing.T) {
	p, out := sized(t, 80, 10, map[string]string{"NO_COLOR": "1"})

	got, err := p.Summary(maintainerView(), nil, 0)

	if err != nil || got != 0 {
		t.Fatalf("Summary = %d, %v", got, err)
	}
	testenv.Golden(t, filepath.Join("testdata", "golden", "summary-dryrun.txt"), []byte(out.String()))
	if !strings.HasSuffix(out.String(), "one command.\n") || strings.HasSuffix(out.String(), "\n\n") {
		t.Errorf("the dry run note adds its own blank line, got %q", tail(out.String()))
	}
	if strings.Contains(out.String(), "\x1b") {
		t.Errorf("colour off output carries an escape: %q", out.String())
	}
}

func TestSummaryItemNamesCannotControlTheTerminal(t *testing.T) {
	p, out := sized(t, 80, 24, nil)
	v := doctor.SummaryView{Title: "Title", Notes: []string{"Codex: keeps its own \x1b]0;owned\x07."}}

	if _, err := p.Summary(v, nil, 0); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(out.String(), "\x1b]0;") || strings.Contains(out.String(), "\x07") {
		t.Errorf("output carries a control sequence: %q", out.String())
	}
}
