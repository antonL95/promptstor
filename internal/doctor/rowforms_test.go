package doctor

import (
	"slices"
	"testing"
)

func TestRowFormsShortenTheHoldersBeforeWhereTheItemGoes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		detail string
		want   []string
	}{
		{"ticked", "Codex, Gemini CLI and opencode → all agents", []string{
			"Codex, Gemini CLI and opencode → all agents",
			"3 agents → all agents",
			"→ all agents",
			"3 agents → all agents",
			"→ all agents",
		}},
		{"but and kept", "Codex → all agents but Antigravity and opencode; Claude Code and Gemini CLI keep their own", []string{
			"Codex → all agents but Antigravity and opencode; Claude Code and Gemini CLI keep their own",
			"1 agent → all agents but Antigravity and opencode; Claude Code and Gemini CLI keep their own",
			"→ all agents but Antigravity and opencode; Claude Code and Gemini CLI keep their own",
			"1 agent → all but 2 agents; 2 agents keep their own",
			"→ all but 2 agents; 2 agents keep their own",
		}},
		{"one excluded and one kept", "Codex → all agents but Antigravity; Claude Code keeps its own", []string{
			"Codex → all agents but Antigravity; Claude Code keeps its own",
			"1 agent → all agents but Antigravity; Claude Code keeps its own",
			"→ all agents but Antigravity; Claude Code keeps its own",
			"1 agent → all but 1 agent; 1 agent keeps its own",
			"→ all but 1 agent; 1 agent keeps its own",
		}},
		{"others", "Codex → all other agents but Antigravity and opencode", []string{
			"Codex → all other agents but Antigravity and opencode",
			"1 agent → all other agents but Antigravity and opencode",
			"→ all other agents but Antigravity and opencode",
			"1 agent → all but 2 other agents",
			"→ all but 2 other agents",
		}},
		{"stays", "stays in Codex and opencode only", []string{"stays in Codex and opencode only", "stays in 2 agents only"}},
		{"anything else", "48 items", []string{"48 items"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := RowForms(tc.detail); !slices.Equal(got, tc.want) {
				t.Errorf("RowForms\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}
