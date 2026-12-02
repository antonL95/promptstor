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

func version(agent string, lines ...string) doctor.DiffVersion {
	v := doctor.DiffVersion{Agent: agent}
	for _, line := range lines {
		op := line[0]
		if op != '+' && op != '-' {
			v.Lines = append(v.Lines, doctor.DiffLine{Op: ' ', Text: line})
			continue
		}
		v.Lines = append(v.Lines, doctor.DiffLine{Op: op, Text: line[1:]})
	}
	return v
}

func ruleDiff() doctor.DiffView {
	claude := version("Claude Code", "Codex: 2 lines differ", "-We're equals.", "+Try to be neutral.")
	claude.Primary = true
	return doctor.DiffView{Kind: "rule", Name: "General", Versions: []doctor.DiffVersion{
		claude,
		version("Codex", "Claude Code: 2 lines differ", "-Try to be neutral.", "+We're equals."),
	}}
}

func skillDiff() doctor.DiffView {
	return doctor.DiffView{Kind: "skill", Name: "testing", Versions: []doctor.DiffVersion{
		version("Claude Code", "Codex: 2 lines differ", "-Run every test.", "+Run the unit tests."),
		version("Codex", "Claude Code: 2 lines differ", "-Run the unit tests.", "+Run every test."),
	}}
}

func bothDiffs() []doctor.DiffView { return []doctor.DiffView{ruleDiff(), skillDiff()} }

type reviewFrame struct {
	screen *screen
	chosen []int
}

func openReview(t *testing.T, p *Prompter, diffs []doctor.DiffView) reviewFrame {
	t.Helper()
	chosen := make([]int, len(diffs))
	for at, diff := range diffs {
		chosen[at] = diff.Chosen
	}
	s := p.reviewScreen(diffs, chosen)
	s.Init()
	cols, rows := p.size()
	s.Update(tea.WindowSizeMsg{Width: cols, Height: rows})
	return reviewFrame{screen: s, chosen: chosen}
}

func (f reviewFrame) view() string { return f.screen.View().Content }

func boxLine(view, text string) string {
	for _, line := range lines(view) {
		if strings.Contains(ansi.Strip(line), text) {
			return line
		}
	}
	return ""
}

func TestReviewGolden(t *testing.T) {
	for _, width := range []int{80, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			p, _ := sized(t, width, 24, map[string]string{"NO_COLOR": "1"})
			view := ansi.Strip(openReview(t, p, bothDiffs()).view())

			testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("review-%d.txt", width)), []byte(view+"\n"))
		})
		t.Run(fmt.Sprintf("%d ansi", width), func(t *testing.T) {
			p, _ := sized(t, width, 24, map[string]string{"COLORFGBG": "15;0"})
			p.profile = colorprofile.TrueColor
			view := openReview(t, p, bothDiffs()).view()

			testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("review-%d-ansi.txt", width)), []byte(view+"\n"))
		})
	}
}

func TestReviewShowsTwoVersionsSideBySide(t *testing.T) {
	p, _ := sized(t, 120, 24, nil)

	view := ansi.Strip(openReview(t, p, bothDiffs()).view())

	for _, together := range [][]string{
		{"Difference 1 of 2  rule General"},
		{"Claude Code  primary", "Codex"},
		{"Try to be neutral.", "We're equals."},
		{"‹ Use Claude Code's version ›"},
	} {
		line := boxLine(view, together[0])
		for _, want := range together {
			if !strings.Contains(line, want) {
				t.Errorf("no line holds %q:\n%s", together, view)
			}
		}
	}
	if strings.Contains(view, "lines differ") || strings.Contains(view, "chosen") || strings.Contains(view, "testing") {
		t.Errorf("view:\n%s", view)
	}
}

func TestReviewColoursTheChosenVersion(t *testing.T) {
	p, _ := sized(t, 120, 24, map[string]string{"COLORFGBG": "15;0"})
	p.profile = colorprofile.TrueColor
	f := openReview(t, p, bothDiffs())
	st := p.styles()
	plain := lipgloss.NewStyle()
	corner := func(style lipgloss.Style) string { return strings.TrimSuffix(style.Render("╭"), ansi.ResetStyle) }
	corners := func(first, second lipgloss.Style) []string { return []string{corner(first), corner(second)} }
	chosen, other := plain.Foreground(st.fuchsia), plain.Foreground(st.gray.GetForeground())
	assertSelected := func(corner []string, green, red, label string) {
		t.Helper()
		view := f.view()
		top := lines(view)[1]
		if first, second := strings.Index(top, corner[0]), strings.LastIndex(top, corner[1]); first < 0 || second <= first {
			t.Errorf("borders are not %q:\n%q", corner, top)
		}
		for what, want := range map[string]string{
			"the added line":   plain.Foreground(st.green).Render(green),
			"the removed line": plain.Foreground(st.red).Render(red),
			"the label":        st.gray.Render(label),
		} {
			if !strings.Contains(view, want) {
				t.Errorf("view lacks %s %q:\n%q", what, want, view)
			}
		}
	}

	assertSelected(corners(chosen, other), "Try to be neutral.", "We're equals.", "primary")

	f.screen.Update(tea.KeyPressMsg{Code: tea.KeyRight})

	assertSelected(corners(other, chosen), "We're equals.", "Try to be neutral.", "chosen")
	if view := ansi.Strip(f.view()); !strings.Contains(view, "Use Codex's version") || strings.Contains(view, "primary") || f.chosen[0] != 1 {
		t.Errorf("chosen %v, view:\n%s", f.chosen, view)
	}
}

func TestReviewBoxesStackWhenNarrow(t *testing.T) {
	long := strings.Repeat("a long instruction ", 8)
	diff := ruleDiff()
	diff.Versions[1] = version("Codex", "Claude Code: 1 line differ", "-Try to be neutral.")
	diff.Versions[0] = version("Claude Code", "Codex: 1 line differ", "-"+long)
	p, _ := sized(t, 60, 24, nil)

	view := openReview(t, p, []doctor.DiffView{diff}).view()

	fitsWidth(t, view, 60)
	shown := ansi.Strip(view)
	if strings.Count(boxLine(shown, "╭"), "╭") != 1 || strings.Count(shown, "╭") != 2 {
		t.Errorf("boxes are not stacked:\n%s", shown)
	}
	if !strings.Contains(boxLine(shown, "a long instruction"), "…") {
		t.Errorf("a long line is not cut:\n%s", shown)
	}
}

func TestReviewFitsAShortTerminal(t *testing.T) {
	removed := []string{"Codex: 9 lines differ"}
	for at := range 9 {
		removed = append(removed, fmt.Sprintf("-codex line %d", at+1))
	}
	own := []string{"Claude Code: 9 lines differ"}
	for at := range 9 {
		own = append(own, fmt.Sprintf("-claude line %d", at+1))
	}
	three := doctor.DiffView{Kind: "skill", Name: "testing", Versions: []doctor.DiffVersion{
		version("Claude Code", removed...), version("Codex", own...), version("Gemini CLI", own...),
	}}
	for _, size := range [][2]int{{80, 24}, {60, 24}, {60, 16}, {120, 10}, {60, 10}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			p, _ := sized(t, size[0], size[1], nil)
			f := openReview(t, p, []doctor.DiffView{three})
			f.screen.Update(tea.KeyPressMsg{Code: tea.KeyRight})

			view := f.view()

			fitsWidth(t, view, size[0])
			shown := ansi.Strip(view)
			if got := len(lines(shown)); got > size[1]-1 {
				t.Errorf("%d rows, want at most %d:\n%s", got, size[1]-1, shown)
			}
			for _, want := range []string{"Difference 1 of 1", "Use Codex's version", "Codex  chosen", "codex line 1"} {
				if !strings.Contains(shown, want) {
					t.Errorf("view lacks %q:\n%s", want, shown)
				}
			}
			if !strings.Contains(shown, "codex line 9") && !strings.Contains(shown, "more") {
				t.Errorf("lines are hidden without saying so:\n%s", shown)
			}
		})
	}
}

func TestReviewSaysWhenAVersionHasNothingToShow(t *testing.T) {
	diff := doctor.DiffView{Kind: "rule", Name: "General", Versions: []doctor.DiffVersion{
		{Agent: "Claude Code"}, {Agent: "Codex"},
	}}
	p, _ := sized(t, 80, 24, nil)

	view := ansi.Strip(openReview(t, p, []doctor.DiffView{diff}).view())

	if strings.Count(view, "no differing lines to show") != 2 {
		t.Errorf("view:\n%s", view)
	}
}

func boxText(view string, box int) string {
	var side, stacked []string
	boxes := -1
	for _, line := range lines(view) {
		if cells := strings.Split(line, "│"); len(cells) > 2*box+2 {
			side = append(side, cells[2*box+1])
		}
		if strings.HasPrefix(line, "╭") && strings.Count(line, "╭") == 1 {
			boxes++
		}
		if boxes == box && strings.Count(line, "│") == 2 {
			stacked = append(stacked, strings.Split(line, "│")[1])
		}
	}
	if boxes < 0 {
		stacked = side
	}
	return strings.Join(strings.Fields(strings.Join(stacked, " ")), " ")
}

func TestReviewMarksLinesCutBeforeTheBoxes(t *testing.T) {
	long := version("Claude Code", "Codex: 30 lines differ", "-codex 1", "-codex 2", "-codex 3")
	long.Differs = 15
	other := version("Codex", "Claude Code: 30 lines differ", "-claude 1", "-claude 2")
	other.Differs = 15
	diff := doctor.DiffView{Kind: "rule", Name: "Releases", Versions: []doctor.DiffVersion{long, other}}
	p, _ := sized(t, 80, 24, nil)

	view := ansi.Strip(openReview(t, p, []doctor.DiffView{diff}).view())

	for _, want := range []string{"… 13 more", "… 12 more"} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
}

func TestReviewCountsLinesItCutsItselfAndThoseCutBefore(t *testing.T) {
	removed := []string{"Codex: 40 lines differ"}
	for at := range 9 {
		removed = append(removed, fmt.Sprintf("-codex line %d", at+1))
	}
	codex := version("Codex")
	codex.Differs = 20
	diff := doctor.DiffView{Kind: "rule", Name: "Releases", Versions: []doctor.DiffVersion{version("Claude Code", removed...), codex}}
	diff.Chosen = 1
	p, _ := sized(t, 80, 12, nil)

	view := ansi.Strip(openReview(t, p, []doctor.DiffView{diff}).view())

	shown := strings.Count(view, "codex line")
	if want := fmt.Sprintf("… %d more", 20-shown); shown == 0 || !strings.Contains(view, want) {
		t.Errorf("%d lines shown, view lacks %q:\n%s", shown, want, view)
	}
}

func TestReviewSaysWhatItCannotShow(t *testing.T) {
	for name, tc := range map[string]struct {
		differs, lacks int
		want           string
	}{
		"cut off entirely":   {differs: 4, want: "4 lines differ, not shown"},
		"one line cut off":   {differs: 1, want: "1 line differs, not shown"},
		"only lacks lines":   {lacks: 3, want: "lacks 3 lines the others have"},
		"only lacks a line":  {lacks: 1, want: "lacks 1 line the others have"},
		"nothing to compare": {want: "no differing lines to show"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, width := range []int{100, 60} {
				quiet := doctor.DiffVersion{Agent: "Codex", Differs: tc.differs, Lacks: tc.lacks}
				diff := doctor.DiffView{Kind: "rule", Name: "General", Versions: []doctor.DiffVersion{
					version("Claude Code"), quiet, version("Gemini CLI"),
				}}
				p, _ := sized(t, width, 24, nil)

				view := openReview(t, p, []doctor.DiffView{diff}).view()

				fitsWidth(t, view, width)
				if !strings.Contains(boxText(ansi.Strip(view), 1), tc.want) {
					t.Errorf("at %d columns the view lacks %q:\n%s", width, tc.want, ansi.Strip(view))
				}
			}
		})
	}
}

func TestReviewDiffTextCannotControlTheTerminal(t *testing.T) {
	diff := doctor.DiffView{Kind: "rule", Name: "bad\x1b]0;name\x07", Versions: []doctor.DiffVersion{
		version("Claude Code", "Codex: 1 line differ", "-theirs\x1b[2J\r\ttab"),
		version("Codex", "Claude Code: 1 line differ", "-\x1b]0;owned\x07\u202emine"),
	}}
	p, out := sized(t, 80, 24, nil, enter)

	if _, err := p.Review([]doctor.DiffView{diff}); err != nil {
		t.Fatal(err)
	}

	for _, unwanted := range []string{"\x1b]0;", "\x07", "\x1b[2J\r", "\t", "\u202e"} {
		if strings.Contains(out.String(), unwanted) {
			t.Errorf("output carries %q: %q", unwanted, out.String())
		}
	}
}

func TestReviewArrowsChangeChoice(t *testing.T) {
	p, out := sized(t, 80, 24, map[string]string{"NO_COLOR": "1"}, right, enter, enter)

	got, err := p.Review(bothDiffs())

	if err != nil || !slices.Equal(got, []int{1, 0}) {
		t.Fatalf("Review = %v, %v; want [1 0]", got, err)
	}
	if want := "✓ rule General  Codex's version\n✓ skill testing  Claude Code's version\n"; !strings.HasSuffix(out.String(), want) {
		t.Errorf("output ends with %q", tail(out.String()))
	}
	if !strings.Contains(ansi.Strip(out.String()), "2 of 2  skill testing") {
		t.Errorf("the second difference was never shown:\n%s", ansi.Strip(out.String()))
	}
}

func TestReviewStartsOnTheChosenVersion(t *testing.T) {
	diffs := bothDiffs()
	diffs[1].Chosen = 1
	p, _ := sized(t, 80, 24, nil, enter, enter)

	got, err := p.Review(diffs)

	if err != nil || !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("Review = %v, %v; want [0 1]", got, err)
	}
}

func TestReviewCancels(t *testing.T) {
	for name, keys := range map[string][]string{
		"ctrl c":               {ctrlC},
		"esc":                  {esc},
		"slash then esc":       {"/", esc},
		"on the second screen": {enter, esc},
	} {
		t.Run(name, func(t *testing.T) {
			p, out := sized(t, 80, 24, nil, keys...)

			got, err := p.Review(bothDiffs())

			var signalled doctor.Signalled
			if got != nil || !errors.Is(err, doctor.ErrCancelled) || errors.As(err, &signalled) {
				t.Fatalf("Review = %v, %v; want a plain cancel", got, err)
			}
			if !strings.HasSuffix(ansi.Strip(out.String()), "cancelled\n") || strings.Contains(out.String(), "✓") {
				t.Errorf("output ends with %q", tail(out.String()))
			}
		})
	}
}

func TestSignalAtTheReviewNamesTheSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			err := signalDuring(t, sig, func(p *Prompter) error {
				_, err := p.Review(bothDiffs())
				return err
			})

			var got doctor.Signalled
			if !errors.Is(err, doctor.ErrCancelled) || !errors.As(err, &got) || got.Signal != sig {
				t.Fatalf("err = %v; want a cancel carrying %v", err, sig)
			}
		})
	}
}

func TestReviewWithNothingToChoose(t *testing.T) {
	p, out := sized(t, 80, 24, nil)

	if got, err := p.Review(nil); got != nil || err != nil || out.String() != "" {
		t.Errorf("Review = %v, %v, printed %q", got, err, out.String())
	}
	if _, err := p.Review([]doctor.DiffView{{Kind: "rule", Name: "General"}}); err == nil {
		t.Error("a difference without versions was accepted")
	}
}
