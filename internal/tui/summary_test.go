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
		Lead:  testLead,
		Grid: doctor.AgentGrid{
			Agents: []string{"Claude Code", "Codex", "Gemini CLI", "opencode", "Antigravity"},
			Kinds: []doctor.GridRow{
				{Label: "Rules", Cells: []cell{{Has: 16, Gains: 3}, {Has: 3, Gains: 16}, {Gains: 19}, {Gains: 19}, {Has: 2, Gains: 17}}},
				{Label: "Skills", Cells: []cell{{Has: 14, Gains: 2}, {Gains: 16}, {Has: 2, Gains: 14}, {Gains: 16}, {Gains: 16}}},
				{Label: "Commands", Cells: []cell{{Has: 3}, {Cannot: 3}, {Gains: 3}, {Gains: 3}, {Gains: 3}}},
				{Label: "Denies", Cells: []cell{{Has: 1}, {Cannot: 1}, {Partly: 1}, {Gains: 1}, {Partly: 1}}},
				{Label: "Permissions", Kept: true, Cells: []cell{{Has: 1}, {}, {}, {}, {}}},
				{Label: "MCP servers", Kept: true, Cells: []cell{{Has: 5}, {Has: 3}, {}, {}, {}}},
				{Label: "Hooks", Kept: true, Cells: []cell{{Has: 3}, {}, {}, {}, {}}},
			},
		},
		Gains: []string{
			"Claude Code  gains 3 rules, 2 skills",
			"Codex        gains 16 rules, 16 skills; cannot take 3 commands, 1 deny",
			"Gemini CLI   gains 19 rules, 14 skills, 3 commands, 1 deny; takes 1 deny only partly",
			"opencode     gains 19 rules, 16 skills, 3 commands, 1 deny",
			"Antigravity  gains 17 rules, 16 skills, 3 commands, 1 deny; takes 1 deny only partly",
		},
		Rows: []doctor.SummaryRow{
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
			p, _ := sized(t, width, 40, map[string]string{"NO_COLOR": "1"})
			view := ansi.Strip(summaryFrame(t, p, maintainerView(), summaryActions))

			testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("summary-%d.txt", width)), []byte(view+"\n"))
		})
		t.Run(fmt.Sprintf("%d ansi", width), func(t *testing.T) {
			p, _ := sized(t, width, 40, map[string]string{"COLORFGBG": "15;0"})
			p.profile = colorprofile.TrueColor
			view := summaryFrame(t, p, maintainerView(), summaryActions)

			testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("summary-%d-ansi.txt", width)), []byte(view+"\n"))
		})
	}
}

func TestStyledSummaryColoursWhatMatters(t *testing.T) {
	p, _ := sized(t, 80, 40, map[string]string{"COLORFGBG": "15;0"})
	p.profile = colorprofile.TrueColor
	v := maintainerView()
	v.Rows = append(v.Rows,
		doctor.SummaryRow{Group: doctor.GroupShared, Value: "19 rules"},
		doctor.SummaryRow{Group: doctor.GroupKept, Value: "8 MCP servers"})
	view := summaryFrame(t, p, v, summaryActions)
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

func eightKindView() doctor.SummaryView {
	v := maintainerView()
	subagents := doctor.GridRow{Label: "Subagents", Cells: []cell{{Has: 2}, {Gains: 2}, {Gains: 2}, {Gains: 2}, {Gains: 2}}}
	v.Grid.Kinds = slices.Insert(v.Grid.Kinds, 3, subagents)
	return v
}

func TestStyledSummaryWithEveryKindFitsEightyByTwentyFour(t *testing.T) {
	v := eightKindView()
	if len(v.Grid.Kinds) != 8 {
		t.Fatalf("%d kinds, want all eight", len(v.Grid.Kinds))
	}
	p, _ := sized(t, 80, 24, nil)
	at := 0

	s, _ := p.summaryScreen(v, summaryActions, &at)

	if s.header == nil {
		t.Fatal("the summary is printed to the scrollback with a bare menu")
	}
	view := ansi.Strip(summaryFrame(t, p, v, summaryActions))
	if got := len(lines(view)); got > 23 {
		t.Errorf("%d rows, want at most 23:\n%s", got, view)
	}
	for _, want := range []string{"Claude Code", "Subagents", "Hooks", "stays not shared", "DIFFERS", "Apply", "Cancel"} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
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
		{"everything", 35, []string{helped, everyNote, bordered}, []string{oneNote}},
		{"the help line goes first", 33, []string{everyNote, bordered}, []string{helped, oneNote}},
		{"then the notes collapse", 28, []string{oneNote, bordered}, []string{helped, everyNote}},
		{"then the border goes", 24, []string{oneNote}, []string{helped, everyNote, bordered}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, _ := sized(t, 80, c.rows, nil)

			view := ansi.Strip(summaryFrame(t, p, maintainerView(), summaryActions))

			if got := len(lines(view)); got > c.rows-1 {
				t.Errorf("%d rows, want at most %d:\n%s", got, c.rows-1, view)
			}
			for _, want := range append(slices.Clone(c.shown), "Apply", "Cancel", "Claude Code", "16 +3", "stays not shared", "DIFFERS", "Undo with one command.") {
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

func TestStyledSummaryAtEightyByTwentyFourGolden(t *testing.T) {
	p, _ := sized(t, 80, 24, map[string]string{"NO_COLOR": "1"})

	view := ansi.Strip(summaryFrame(t, p, maintainerView(), summaryActions))

	testenv.Golden(t, filepath.Join("testdata", "golden", "summary-80x24.txt"), []byte(view+"\n"))
}

func TestCollapsedNotesStayInTheScrollback(t *testing.T) {
	p, out := sized(t, 80, 24, map[string]string{"NO_COLOR": "1"}, enter)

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
	p, _ := sized(t, 80, 24, nil)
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
	for _, want := range []string{"│ Rules", "DIFFERS", "! Antigravity: enforces", "Undo with one command.", "▌ Apply"} {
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
