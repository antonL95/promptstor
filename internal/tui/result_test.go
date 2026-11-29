package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/testenv"
)

const resultSnapshot = "20261129T034149Z-2a0c"

func maintainerResult() doctor.ResultView {
	everything := "19 rules · 16 skills · 1 deny"
	return doctor.ResultView{
		Agents: []doctor.ResultAgent{
			{Name: "Claude Code", Primary: true, Got: everything},
			{Name: "Codex", Got: everything},
			{Name: "Gemini CLI", Got: everything, Note: "via ~/.gemini/promptstor.md"},
			{Name: "opencode", Got: everything, Note: "via ~/.config/opencode/promptstor.md"},
			{Name: "Antigravity", Partial: true, Got: "15 of 19 rules, 16 skills and 1 deny", Note: "relies on Gemini CLI's memory file, which is behind a symlink and cannot be written"},
		},
		TryIt:    `ask Gemini CLI about your "General" rules`,
		Snapshot: resultSnapshot,
		Problems: []string{
			"~/.codex/config.toml is blocked (shared file conflict: two owners)",
			"Claude Code: Reviews in ~/.claude/CLAUDE.md: PromptStor's part of this file is still there",
		},
		CodexHooks: true,
	}
}

func shownResult(t *testing.T, width int, v doctor.ResultView) string {
	t.Helper()
	p, out := sized(t, width, 24, map[string]string{"NO_COLOR": "1"})
	p.Result(v)
	return out.String()
}

func TestResultGolden(t *testing.T) {
	for _, width := range []int{80, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			shown := shownResult(t, width, maintainerResult())

			if strings.Contains(shown, "\x1b") {
				t.Errorf("colour off output carries an escape: %q", shown)
			}
			fitsWidth(t, shown, width-1)
			testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("result-%d.txt", width)), []byte(shown))
		})
		t.Run(fmt.Sprintf("%d ansi", width), func(t *testing.T) {
			p, out := sized(t, width, 24, map[string]string{"COLORFGBG": "15;0"})
			p.profile = colorprofile.TrueColor

			p.Result(maintainerResult())

			testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("result-%d-ansi.txt", width)), []byte(out.String()))
		})
	}
}

func TestResultColoursWhatMatters(t *testing.T) {
	p, out := sized(t, 80, 24, map[string]string{"COLORFGBG": "15;0"})
	p.profile = colorprofile.TrueColor

	p.Result(maintainerResult())

	st := p.styles()
	plain := lipgloss.NewStyle()
	for what, want := range map[string]string{
		"the green bold headline": plain.Foreground(st.green).Bold(true).Render("✓ Your agents now share one setup"),
		"the full agent mark":     plain.Foreground(st.green).Render("✓"),
		"the partial agent mark":  plain.Foreground(st.yellow).Render("!"),
		"the PRIMARY pill":        pill("PRIMARY", st.fuchsia),
		"the TRY IT pill":         pill("TRY IT", st.green),
		"the UNDO pill":           pill("UNDO", st.gray.GetForeground()),
		"the DETAILS pill":        pill("DETAILS", st.gray.GetForeground()),
		"the red problem marker":  plain.Foreground(st.red).Render("●"),
		"the dim branch":          st.gray.Render("├─"),
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("result lacks %s %q:\n%q", what, want, out.String())
		}
	}
}

func TestResultShowsEverythingInOrder(t *testing.T) {
	shown := shownResult(t, 80, maintainerResult())

	at := 0
	for _, want := range []string{
		"✓ Your agents now share one setup",
		"├─ ✓ Claude Code", "PRIMARY",
		"├─ ✓ Codex",
		"├─ ✓ Gemini CLI", "via ~/.gemini/promptstor.md",
		"├─ ✓ opencode",
		"└─ ! Antigravity", "15 of 19 rules",
		"TRY IT", "UNDO", "promptstor restore " + resultSnapshot, "DETAILS", "promptstor status",
		"Needs you, run promptstor doctor", "● ~/.codex/config.toml", "● Claude Code: Reviews",
		"Note: " + doctor.NoteCodexHooks + ".",
	} {
		found := strings.Index(shown[at:], want)
		if found < 0 {
			t.Fatalf("result lacks %q after offset %d:\n%s", want, at, shown)
		}
		at += found + len(want)
	}
	if !strings.HasSuffix(shown, doctor.NoteCodexHooks+".\n") {
		t.Errorf("the Codex hooks note is not last:\n%s", shown)
	}
}

func TestResultLeavesOutWhatItHasNot(t *testing.T) {
	shown := shownResult(t, 80, doctor.ResultView{
		Headline: "Done. Only Codex was found, so nothing is shared yet. Its 1 rule is now in the library.",
		Agents:   []doctor.ResultAgent{{Name: "Codex", Primary: true}},
	})

	if !strings.Contains(strings.Join(strings.Fields(shown), " "), "✓ Done. Only Codex was found, so nothing is shared yet.") {
		t.Errorf("headline missing:\n%s", shown)
	}
	for _, unwanted := range []string{"share one setup", "TRY IT", "UNDO", "Needs you", "Note:"} {
		if strings.Contains(shown, unwanted) {
			t.Errorf("result shows %q:\n%s", unwanted, shown)
		}
	}
	if !strings.Contains(shown, "└─ ✓ Codex") || !strings.Contains(shown, "DETAILS") {
		t.Errorf("result:\n%s", shown)
	}
}

func TestResultWithNothingSharedDrawsNoAgents(t *testing.T) {
	shown := shownResult(t, 80, doctor.ResultView{Headline: "Done. Nothing is shared yet.", Snapshot: resultSnapshot})

	want := "\n✓ Done. Nothing is shared yet.\n\n  UNDO    promptstor restore " + resultSnapshot + "\n DETAILS  promptstor status\n"
	if shown != want {
		t.Errorf("result %q, want %q", shown, want)
	}
}

func TestResultWidth60KeepsTheBranchAndTheWords(t *testing.T) {
	shown := shownResult(t, 60, maintainerResult())

	fitsWidth(t, shown, 59)
	words := strings.Join(strings.Fields(strings.ReplaceAll(shown, "│", " ")), " ")
	for _, want := range []string{"which is behind a symlink and cannot be written", "part of this file is still there"} {
		if !strings.Contains(words, want) {
			t.Errorf("result lost %q:\n%s", want, shown)
		}
	}
	tree := shown[strings.Index(shown, "├─"):strings.Index(shown, "└─")]
	for _, line := range lines(tree) {
		if !strings.HasPrefix(line, "├─") && !strings.HasPrefix(line, "│") {
			t.Errorf("the tree is broken at %q:\n%s", line, shown)
		}
	}
}

func TestResultNamesCannotControlTheTerminal(t *testing.T) {
	p, out := sized(t, 80, 24, nil)
	hostile := "x\x1b]0;owned\x07"

	p.Result(doctor.ResultView{
		Headline: hostile,
		Agents:   []doctor.ResultAgent{{Name: hostile, Got: hostile, Note: hostile, Partial: true}},
		TryIt:    hostile, Snapshot: hostile, Problems: []string{hostile},
	})

	if shown := out.String(); strings.Contains(shown, "\x1b]0;") || strings.Contains(shown, "\x07") {
		t.Errorf("output carries a control sequence: %q", ansi.Strip(shown))
	}
}
