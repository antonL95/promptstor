package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/testenv"
)

var (
	handOptions    = []string{"Decide later (this file is not synced until then)", "Keep my edit, every agent gets it", "Put the library version back"}
	removedOptions = []string{"Decide later (this file is not synced until then)", "Keep my edit, PromptStor stops managing it here", "Remove it anyway"}
)

type decisionCase struct {
	view    doctor.DecisionView
	options []string
	def     int
}

func handDecision() decisionCase {
	return decisionCase{options: handOptions, view: doctor.DecisionView{
		Position: "1 of 2",
		Title:    "commit-style was edited by hand",
		Where:    "in ~/.claude/CLAUDE.md, Claude Code",
		Library:  "Write subject in imperative.\nKeep it under 50 chars.",
		Edit:     "Write subject in imperative.\nKeep it under 72 chars.",
	}}
}

func ackDecision() decisionCase {
	return decisionCase{options: []string{"Yes", "No"}, def: 1, view: doctor.DecisionView{
		Position: "2 of 2",
		Title:    "Codex needs your OK for the deny no-curl-pipe",
		Detail:   "deny commands cannot be expressed",
	}}
}

func removedDecision() decisionCase {
	return decisionCase{options: removedOptions, view: doctor.DecisionView{
		Position: "1 of 1",
		Title:    "release-notes was edited by hand",
		Where:    "in ~/.agents/skills/release-notes/SKILL.md, Codex",
		Removed:  true,
		Edit:     "Collect the merged changes.\nEdited by hand.",
	}}
}

func decisionFrame(t *testing.T, p *Prompter, c decisionCase) string {
	t.Helper()
	at := c.def
	s, _ := p.decisionScreen(c.view, c.options, &at)
	s.Init()
	cols, rows := p.size()
	s.Update(tea.WindowSizeMsg{Width: cols, Height: rows})
	return s.View().Content
}

func TestDecisionGolden(t *testing.T) {
	cases := []struct {
		name   string
		c      decisionCase
		width  int
		colour bool
	}{
		{"handedit-80", handDecision(), 80, false},
		{"handedit-80-ansi", handDecision(), 80, true},
		{"handedit-120", handDecision(), 120, false},
		{"handedit-120-ansi", handDecision(), 120, true},
		{"handedit-narrow", handDecision(), 56, false},
		{"ack-80", ackDecision(), 80, false},
		{"removed-80", removedDecision(), 80, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := map[string]string{"NO_COLOR": "1"}
			if c.colour {
				env = map[string]string{"COLORFGBG": "15;0"}
			}
			p, _ := sized(t, c.width, 24, env)
			if c.colour {
				p.profile = colorprofile.TrueColor
			}

			view := decisionFrame(t, p, c.c)

			if !c.colour {
				view = ansi.Strip(view)
				fitsWidth(t, view, c.width-1)
			}
			testenv.Golden(t, filepath.Join("testdata", "golden", "decide-"+c.name+".txt"), []byte(view+"\n"))
		})
	}
}

func TestDecisionColoursTheTwoSides(t *testing.T) {
	p, _ := sized(t, 80, 24, map[string]string{"COLORFGBG": "15;0"})
	p.profile = colorprofile.TrueColor

	view := decisionFrame(t, p, handDecision())

	st := p.styles()
	plain := lipgloss.NewStyle()
	corner := func(style lipgloss.Style) string { return strings.TrimSuffix(style.Render("╭"), ansi.ResetStyle) }
	top := boxLine(view, "╭")
	library, edit := strings.Index(top, corner(plain.Foreground(st.indigo))), strings.Index(top, corner(plain.Foreground(st.fuchsia)))
	if library < 0 || edit <= library {
		t.Errorf("borders are not indigo then fuchsia:\n%q", top)
	}
	for what, want := range map[string]string{
		"the position":       st.gray.Render("1 of 2"),
		"the library's line": plain.Foreground(st.red).Render("Keep it under 50 chars."),
		"the edit's line":    plain.Foreground(st.green).Render("Keep it under 72 chars."),
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %s:\n%q", what, view)
		}
	}
}

func TestAHeldUnitsLibrarySideIsAGrayNote(t *testing.T) {
	p, _ := sized(t, 80, 24, map[string]string{"COLORFGBG": "15;0"})
	p.profile = colorprofile.TrueColor
	c := handDecision()
	c.view.Library, c.view.Held = "", true

	view := decisionFrame(t, p, c)

	st := p.styles()
	if !strings.Contains(view, st.gray.Render("(not part of this sync)")) {
		t.Errorf("no gray note:\n%q", view)
	}
	if !strings.Contains(view, lipgloss.NewStyle().Foreground(st.green).Render("Keep it under 72 chars.")) {
		t.Errorf("the edit is not shown:\n%q", view)
	}
}

func longDecision() decisionCase {
	c := handDecision()
	var library, edit []string
	for at := range 40 {
		library = append(library, fmt.Sprintf("line %d", at))
		edit = append(edit, fmt.Sprintf("line %d", at))
	}
	for at := 20; at < 40; at++ {
		edit[at] = fmt.Sprintf("changed %d", at)
	}
	c.view.Library, c.view.Edit = strings.Join(library, "\n"), strings.Join(edit, "\n")
	return c
}

func TestLongDecisionTextsAreCutAroundTheDifference(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {56, 24}, {80, 14}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			p, _ := sized(t, size[0], size[1], nil)

			view := ansi.Strip(decisionFrame(t, p, longDecision()))

			if got := len(lines(view)); got > size[1]-1 {
				t.Errorf("%d rows, want at most %d:\n%s", got, size[1]-1, view)
			}
			fitsWidth(t, view, size[0]-1)
			for _, want := range []string{"line 19", "changed 20", " more", "Put the library version back"} {
				if !strings.Contains(view, want) {
					t.Errorf("view lacks %q:\n%s", want, view)
				}
			}
			if strings.Contains(view, "line 5 ") {
				t.Errorf("unchanged lines far above are shown:\n%s", view)
			}
		})
	}
}

func TestADifferenceAtTheEndOfALongLineStaysVisible(t *testing.T) {
	c := handDecision()
	long := strings.Repeat("keep the subject short ", 4)
	c.view.Library, c.view.Edit = long+"under fifty", long+"under seventy"
	p, _ := sized(t, 80, 24, nil)

	view := ansi.Strip(decisionFrame(t, p, c))

	fitsWidth(t, view, 79)
	for _, want := range []string{"fifty", "seventy"} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
}

func TestWhatADecisionScreenCannotHoldStaysInTheScrollback(t *testing.T) {
	p, out := sized(t, 80, 8, map[string]string{"NO_COLOR": "1"}, enter)

	if _, err := p.Decide(handDecision().view, handOptions, 0); err != nil {
		t.Fatal(err)
	}

	shown := ansi.Strip(out.String())
	for _, want := range []string{"in ~/.claude/CLAUDE.md, Claude Code", "Keep it under 72 chars."} {
		if !strings.Contains(shown, want) {
			t.Errorf("%q was never shown:\n%s", want, shown)
		}
	}
}

func TestDecideAnswersWithTheChosenOption(t *testing.T) {
	p, out := sized(t, 80, 24, nil, enter)

	got, err := p.Decide(handDecision().view, handOptions, 2)

	if err != nil || got != 2 {
		t.Fatalf("Decide = %d, %v; want 2", got, err)
	}
	if !strings.HasSuffix(ansi.Strip(out.String()), "✓ commit-style was edited by hand  Put the library version back\n") {
		t.Errorf("output ends with %q", tail(out.String()))
	}
}

func TestDecideCancels(t *testing.T) {
	for name, press := range map[string]string{"ctrl c": ctrlC, "esc": esc} {
		t.Run(name, func(t *testing.T) {
			p, _ := sized(t, 80, 24, nil, press)

			_, err := p.Decide(handDecision().view, handOptions, 0)

			if !errors.Is(err, doctor.ErrCancelled) {
				t.Fatalf("err = %v; want ErrCancelled", err)
			}
		})
	}
}

func TestDecisionTextCannotControlTheTerminal(t *testing.T) {
	p, out := sized(t, 80, 24, nil, enter)
	hostile := "x\x1b]0;owned\x07"
	v := doctor.DecisionView{Position: hostile, Title: hostile, Where: hostile, Library: hostile, Edit: hostile + "y", Detail: hostile}

	if _, err := p.Decide(v, []string{"Yes"}, 0); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(out.String(), "\x1b]0;") || strings.Contains(out.String(), "\x07") {
		t.Errorf("output carries a control sequence: %q", out.String())
	}
}
