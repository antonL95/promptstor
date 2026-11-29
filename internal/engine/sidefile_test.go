package engine_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/managed"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/plan"
)

type rulesMove func(t *testing.T, env paths.Env, e *engine.Engine, rules string) string

func rulesMoves() map[string]rulesMove {
	return map[string]rulesMove{
		"symlinked": func(t *testing.T, env paths.Env, _ *engine.Engine, rules string) string {
			t.Helper()
			moved := at(env, "dotfiles/CLAUDE.md")
			if err := os.MkdirAll(filepath.Dir(moved), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(rules, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(moved, rules); err != nil {
				t.Fatal(err)
			}
			return moved
		},
		"external": func(_ *testing.T, _ paths.Env, e *engine.Engine, rules string) string {
			e.Config.External = []string{rules}
			return rules
		},
	}
}

func TestSideFileWithheldWhileTheOldSectionStays(t *testing.T) {
	states := map[string]string{"symlinked": "now symlinked", "external": "now managed externally"}
	for name, move := range rulesMoves() {
		t.Run(name, func(t *testing.T) {
			env := home(t)
			e := newEngine(env, adapter.ClaudeCode)
			if _, _, err := e.Sync("", plan.Options{}); err != nil {
				t.Fatal(err)
			}
			rules := at(env, ".claude/CLAUDE.md")
			real := move(t, env, &e, rules)
			side := at(env, ".claude/rules/promptstor.md")

			p := mustPlan(t, e, "")

			if c, found := changeFor(p, side); found {
				t.Errorf("side file planned while the old section stays: %+v", c.Op)
			}
			want := "PromptStor's section is still in ~/.claude/CLAUDE.md (" + states[name] + "); remove it there, then run promptstor sync to use ~/.claude/rules/promptstor.md"
			reports := reportFor(p, ruleID)
			if len(reports) != 1 || reports[0].Reason != want || reports[0].Tool != adapter.ClaudeCode {
				t.Errorf("reports %+v", reports)
			}

			data, err := os.ReadFile(real)
			if err != nil {
				t.Fatal(err)
			}
			cleaned, err := managed.RemoveSection(data)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, real, string(cleaned))

			p = mustPlan(t, e, "")

			c, found := changeFor(p, side)
			if !found || c.Op != plan.OpCreate || c.Blocked != "" {
				t.Errorf("side file not planned once the section is gone: %+v", c)
			}
			if reports := reportFor(p, ruleID); len(reports) != 0 {
				t.Errorf("still reported: %+v", reports)
			}
		})
	}
}
