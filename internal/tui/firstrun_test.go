package tui

import (
	"path/filepath"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/testenv"
)

func TestFirstRunPickerAndChangeListGolden(t *testing.T) {
	p, _ := prompter(t, nil)
	question := "Which agent do you use most?\nPromptStor gathers the rules, skills and commands of every agent into one library and gives the whole library back to each of them. When two agents have different versions of the same item, this one's version is used."
	agents := []string{"Antigravity\t0 items", "Claude Code\t36 items", "Codex\t24 items", "Gemini CLI\t12 items", "opencode\t4 items"}
	cursor := 1
	rules := []string{
		"General\tClaude Code and Codex → all agents\tstays in Claude Code and Codex only",
		"Commit style\tClaude Code → all agents\tstays in Claude Code only",
		"SQL migrations\tCodex → all agents\tstays in Codex only",
		"Scratch notes\tClaude Code → all agents\tstays in Claude Code only",
	}
	question80 := "Rules" + doctor.TickHint + "\nTicked items go to every agent. Unticked ones stay where they are."

	for name, s := range map[string]*screen{
		"picker-80.txt":     p.selectScreen(question, agents, &cursor),
		"changelist-80.txt": p.multiSelectScreen(question80, rules, &[]int{0, 1, 2}),
	} {
		t.Run(name, func(t *testing.T) {
			testenv.Golden(t, filepath.Join("testdata", "golden", name), []byte(ansi.Strip(firstFrame(s))+"\n"))
		})
	}
}
