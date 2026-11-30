package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/testenv"
)

var driftActions = []string{"Decide the 2 things", "Sync the 2 files now, decide later", "Show what would change", "Cancel"}

func knownLimits() []doctor.KnownLine {
	return []doctor.KnownLine{
		{Agent: "Antigravity", Mark: doctor.KnownCannot, What: "19 rules", Cause: "Gemini CLI's memory file is a symlink"},
		{Agent: "Antigravity", Mark: doctor.KnownPartly, What: "1 deny", Cause: "not enforced in the Antigravity App and IDE"},
		{Agent: "Codex", Mark: doctor.KnownCannot, What: "3 commands", Cause: "Codex has no custom commands"},
		{Agent: "opencode", Mark: doctor.KnownElsewhere, What: "4 MCP servers", Cause: "managed in ~/.config/opencode/opencode.json"},
	}
}

func inSyncView() doctor.DriftView {
	return doctor.DriftView{
		Header: "5 agents · library 0de2a87 · checked just now",
		InSync: true,
		Lead:   "Every agent matches the library.",
		Known:  knownLimits(),
	}
}

func driftedView() doctor.DriftView {
	return doctor.DriftView{
		Header: "5 agents · library 0de2a87 · checked just now",
		Lead:   "Since the last check",
		Rows: []doctor.DriftRow{
			{Group: doctor.DriftDecide, Text: "commit-style edited by hand in Claude Code"},
			{Group: doctor.DriftDecide, Text: "no-curl-pipe: new deny, Codex needs your OK"},
			{Group: doctor.DriftSync, Text: "2 files out of date · Codex · 1 file blocked by an open decision"},
			{Group: doctor.DriftKnown, Text: "4 limits"},
		},
		Known: knownLimits(),
	}
}

func driftFrame(t *testing.T, p *Prompter, v doctor.DriftView, actions []string) string {
	t.Helper()
	at := 0
	s, _ := p.driftScreen(v, actions, &at)
	s.Init()
	cols, rows := p.size()
	s.Update(tea.WindowSizeMsg{Width: cols, Height: rows})
	return s.View().Content
}

func shownDrift(t *testing.T, p *Prompter, out *watched, v doctor.DriftView, actions []string) string {
	t.Helper()
	if actions != nil {
		return driftFrame(t, p, v, actions) + "\n"
	}
	if _, err := p.Drift(v, nil, 0); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestDriftGolden(t *testing.T) {
	cases := map[string]struct {
		view    doctor.DriftView
		actions []string
	}{
		"insync": {view: inSyncView()},
		"drift":  {view: driftedView(), actions: driftActions},
	}
	for name, c := range cases {
		for _, width := range []int{80, 120} {
			t.Run(fmt.Sprintf("%s %d", name, width), func(t *testing.T) {
				p, out := sized(t, width, 40, map[string]string{"NO_COLOR": "1"})

				shown := ansi.Strip(shownDrift(t, p, out, c.view, c.actions))

				fitsWidth(t, shown, width-1)
				testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("drift-%s-%d.txt", name, width)), []byte(shown))
			})
			t.Run(fmt.Sprintf("%s %d ansi", name, width), func(t *testing.T) {
				p, out := sized(t, width, 40, map[string]string{"COLORFGBG": "15;0"})
				p.profile = colorprofile.TrueColor

				shown := shownDrift(t, p, out, c.view, c.actions)

				testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("drift-%s-%d-ansi.txt", name, width)), []byte(shown))
			})
		}
	}
}

func TestDriftColoursWhatMatters(t *testing.T) {
	p, _ := sized(t, 80, 40, map[string]string{"COLORFGBG": "15;0"})
	p.profile = colorprofile.TrueColor
	v := driftedView()
	v.Rows = append(v.Rows, doctor.DriftRow{Group: doctor.DriftFixByHand, Text: "remove it there by hand"})
	v.Rows[0].Choice = "OK given"

	view := driftFrame(t, p, v, driftActions)

	st := p.styles()
	plain := lipgloss.NewStyle()
	for what, want := range map[string]string{
		"the DRIFT pill":    pill("DRIFT", st.yellow),
		"the DECIDE pill":   pillOf("DECIDE", st.yellow, 13),
		"the SYNC pill":     pillOf("SYNC", st.green, 13),
		"the FIX pill":      pillOf("FIX BY HAND", st.red, 13),
		"the KNOWN pill":    pillOf("KNOWN", st.gray.GetForeground(), 13),
		"the choice":        st.gray.Render("OK given"),
		"the cannot mark":   plain.Foreground(st.yellow).Render("!"),
		"the elsewhere dot": st.gray.Render("·"),
		"the count":         plain.Bold(true).Render("19 rules"),
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %s:\n%s", what, view)
		}
	}
	p, out := sized(t, 80, 40, map[string]string{"COLORFGBG": "15;0"})
	p.profile = colorprofile.TrueColor
	if _, err := p.Drift(inSyncView(), nil, 0); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), pill("IN SYNC", p.styles().green)) {
		t.Errorf("no green IN SYNC pill:\n%s", out.String())
	}
}

func crowdedDrift(rows, known int) doctor.DriftView {
	v := driftedView()
	v.Rows = nil
	for i := range rows {
		v.Rows = append(v.Rows, doctor.DriftRow{Group: doctor.DriftDecide, Text: fmt.Sprintf("rule %d edited by hand in Claude Code", i)})
	}
	v.Known = nil
	for i := range known {
		v.Known = append(v.Known, doctor.KnownLine{Agent: "Codex", Mark: doctor.KnownCannot, What: "1 rule", Cause: fmt.Sprintf("cause %d", i)})
	}
	return v
}

func TestDriftFitsEightyByTwentyFour(t *testing.T) {
	cases := map[string]struct {
		view          doctor.DriftView
		shown, hidden []string
	}{
		"the help goes":      {view: driftedView(), shown: []string{"19 rules", "╭"}, hidden: []string{"esc cancel"}},
		"limits collapse":    {view: crowdedDrift(4, 20), shown: []string{"rule 3 edited", "! 20 known limits (listed above)", "╭"}, hidden: []string{"cause 7"}},
		"the border goes":    {view: crowdedDrift(12, 20), shown: []string{"rule 11 edited", "20 known limits"}, hidden: []string{"╭"}},
		"only the menu left": {view: crowdedDrift(30, 20), hidden: []string{"edited by hand"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p, _ := sized(t, 80, 24, nil)

			view := ansi.Strip(driftFrame(t, p, c.view, driftActions))

			if got := len(lines(view)); got > 23 {
				t.Errorf("%d rows, want at most 23:\n%s", got, view)
			}
			fitsWidth(t, view, 79)
			for _, want := range append(slices.Clone(c.shown), "Decide the 2 things", "Cancel") {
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

func TestWhatTheDriftScreenCannotHoldStaysInTheScrollback(t *testing.T) {
	for name, v := range map[string]doctor.DriftView{"collapsed limits": crowdedDrift(4, 20), "too many rows": crowdedDrift(30, 20)} {
		t.Run(name, func(t *testing.T) {
			p, out := sized(t, 80, 24, map[string]string{"NO_COLOR": "1"}, enter)

			if _, err := p.Drift(v, driftActions, 0); err != nil {
				t.Fatal(err)
			}

			shown := ansi.Strip(out.String())
			for _, want := range []string{"cause 7", v.Rows[len(v.Rows)-1].Text} {
				if !strings.Contains(shown, want) {
					t.Errorf("%q was never shown:\n%s", want, shown)
				}
			}
		})
	}
}

func TestDriftAnswersWithTheChosenAction(t *testing.T) {
	p, out := sized(t, 80, 40, nil, enter)

	got, err := p.Drift(driftedView(), driftActions, 2)

	if err != nil || got != 2 {
		t.Fatalf("Drift = %d, %v; want 2", got, err)
	}
	if !strings.HasSuffix(ansi.Strip(out.String()), "✓ Since the last check  Show what would change\n") {
		t.Errorf("output ends with %q", tail(out.String()))
	}
}

func TestDriftCancels(t *testing.T) {
	for name, press := range map[string]string{"ctrl c": ctrlC, "esc": esc} {
		t.Run(name, func(t *testing.T) {
			p, _ := sized(t, 80, 40, nil, press)

			_, err := p.Drift(driftedView(), driftActions, 0)

			if !errors.Is(err, doctor.ErrCancelled) {
				t.Fatalf("err = %v; want ErrCancelled", err)
			}
		})
	}
}

func TestDriftTextCannotControlTheTerminal(t *testing.T) {
	p, out := sized(t, 80, 40, nil)
	hostile := "x\x1b]0;owned\x07"
	v := doctor.DriftView{
		Header: hostile,
		Lead:   hostile,
		Rows:   []doctor.DriftRow{{Group: doctor.DriftDecide, Text: hostile, Choice: hostile}},
		Known:  []doctor.KnownLine{{Agent: hostile, Mark: doctor.KnownCannot, What: hostile, Cause: hostile}},
	}

	if _, err := p.Drift(v, nil, 0); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(out.String(), "\x1b]0;") || strings.Contains(out.String(), "\x07") {
		t.Errorf("output carries a control sequence: %q", out.String())
	}
}
