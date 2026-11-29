package doctor

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/config"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/paths"
)

type applyingPrompter struct{}

func (applyingPrompter) Select(q string, opts []string, def int) (int, error) {
	if q == questionApply {
		return slices.Index(opts, "yes"), nil
	}
	return def, nil
}

func (applyingPrompter) MultiSelect(_ string, _ []string, defs []int) ([]int, error) {
	return defs, nil
}

func (applyingPrompter) Confirm(_ string, def bool) (bool, error) { return def, nil }

func replaceEngine(env paths.Env) engine.Engine {
	return engine.Engine{
		Env:      env,
		Adapters: adapter.All(),
		Now:      func() time.Time { return time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC) },
	}
}

func applyFirstRun(t *testing.T, env paths.Env, primary string) config.Config {
	t.Helper()
	var out strings.Builder
	if _, err := Run(replaceEngine(env), applyingPrompter{}, &out, Options{Primary: primary}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}
	cfg, found, err := config.Load(env.ConfigFile())
	if err != nil || !found {
		t.Fatalf("config not saved: %v\n%s", err, out.String())
	}
	return cfg
}

func contentOf(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func skillDocument(description, body string) string {
	return "---\nname: testing\ndescription: " + description + "\n---\n" + body + "\n"
}

func claudeSkill(env paths.Env, name string) string {
	return filepath.Join(env.Home, ".claude", "skills", "testing", name)
}

func sharedSkill(env paths.Env, name string) string {
	return filepath.Join(env.Home, ".agents", "skills", "testing", name)
}

var (
	claudeVersion = skillDocument("Run the tests.", "Run the unit tests.")
	codexVersion  = skillDocument("Run every test.", "Run every test.")
)

func differingSkillHome(t *testing.T) paths.Env {
	t.Helper()
	env := fiveAgentHome(t)
	env.StateHome = filepath.Join(t.TempDir(), "state")
	addFile(t, claudeSkill(env, "SKILL.md"), claudeVersion)
	addFile(t, claudeSkill(env, "checklist.md"), "Claude checklist.\n")
	addFile(t, sharedSkill(env, "SKILL.md"), codexVersion)
	addFile(t, sharedSkill(env, "checklist.md"), "Codex checklist.\n")
	return env
}

func TestLosingCopyIsReplacedAndInTheSnapshot(t *testing.T) {
	env := differingSkillHome(t)
	extra := claudeSkill(env, "extra.md")
	addFile(t, extra, "Only Claude has this file.\n")

	cfg := applyFirstRun(t, env, adapter.Codex)

	for _, name := range []string{"SKILL.md", "checklist.md"} {
		if got, want := contentOf(t, claudeSkill(env, name)), contentOf(t, sharedSkill(env, name)); got != want {
			t.Errorf("claude %s differs from the codex version:\n%s\n--- want\n%s", name, got, want)
		}
		if !slices.Contains(cfg.Adopted, claudeSkill(env, name)) {
			t.Errorf("config adopted %v lacks %s", cfg.Adopted, claudeSkill(env, name))
		}
	}
	if got := contentOf(t, claudeSkill(env, "SKILL.md")); !strings.Contains(got, "Run every test.") {
		t.Errorf("claude skill after apply:\n%s", got)
	}
	if got := contentOf(t, extra); got != "Only Claude has this file.\n" {
		t.Errorf("a file the winner does not have changed: %q", got)
	}

	if _, err := replaceEngine(env).Backups().Restore(cfg.FirstRunSnapshot, "", false); err != nil {
		t.Fatal(err)
	}
	if got := contentOf(t, claudeSkill(env, "SKILL.md")); got != claudeVersion {
		t.Errorf("restored SKILL.md:\n%q\nwant\n%q", got, claudeVersion)
	}
	if got := contentOf(t, claudeSkill(env, "checklist.md")); got != "Claude checklist.\n" {
		t.Errorf("restored checklist.md: %q", got)
	}
}

func TestReplacementsAreTheLosingFilesOnly(t *testing.T) {
	env := differingSkillHome(t)

	c, s := decideIn(t, env, &onlyPrimary{}, adapter.Codex)
	d := &doctor{e: replaceEngine(env)}

	want := []string{claudeSkill(env, "SKILL.md"), claudeSkill(env, "checklist.md")}
	slices.Sort(want)
	if got := d.replacements(c); !slices.Equal(got, want) {
		t.Errorf("replacements %v, want %v", got, want)
	}
	for _, path := range want {
		if !slices.Contains(s.adoption.adopt, path) {
			t.Errorf("adopted %v lacks %s", s.adoption.adopt, path)
		}
	}
	if skill := findChoice(t, c, library.KindSkill, "testing"); slices.Contains(skill.cand.it.Targets.Exclude, adapter.ClaudeCode) {
		t.Errorf("claude-code is excluded: %v", skill.cand.it.Targets.Exclude)
	}
}

func linkInto(t *testing.T, env paths.Env, path string) string {
	t.Helper()
	target := filepath.Join(env.Home, "dotfiles", filepath.Base(path))
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	return target
}

func TestSymlinkedLosingCopyIsLeftAlone(t *testing.T) {
	for _, tc := range []struct {
		name   string
		linked func(env paths.Env) string
		copies int
	}{
		{"skill folder", func(env paths.Env) string { return filepath.Dir(claudeSkill(env, "SKILL.md")) }, 1},
		{"skills folder", func(env paths.Env) string { return filepath.Join(env.Home, ".claude", "skills") }, 2},
		{"skill file", func(env paths.Env) string { return claudeSkill(env, "SKILL.md") }, 1},
		{"attachment", func(env paths.Env) string { return claudeSkill(env, "checklist.md") }, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := differingSkillHome(t)
			plain, _ := decideIn(t, env, &onlyPrimary{}, adapter.Codex)
			linkInto(t, env, tc.linked(env))

			c, _ := decideIn(t, env, &onlyPrimary{}, adapter.Codex)

			if c.leftAlone != plain.leftAlone+tc.copies {
				t.Errorf("left alone %d, want %d", c.leftAlone, plain.leftAlone+tc.copies)
			}
			if got := (&doctor{e: replaceEngine(env)}).replacements(c); len(got) != 0 {
				t.Errorf("replacements %v, want none", got)
			}
			applyFirstRun(t, env, adapter.Codex)
			if got := contentOf(t, claudeSkill(env, "SKILL.md")); got != claudeVersion {
				t.Errorf("symlinked copy SKILL.md written:\n%s", got)
			}
			if got := contentOf(t, claudeSkill(env, "checklist.md")); got != "Claude checklist.\n" {
				t.Errorf("symlinked copy checklist.md written: %q", got)
			}
		})
	}
}

func TestIdenticalCopyKeepsItsOriginal(t *testing.T) {
	env := fiveAgentHome(t)
	addFile(t, claudeSkill(env, "SKILL.md"), codexVersion)
	addFile(t, sharedSkill(env, "SKILL.md"), codexVersion)

	applyFirstRun(t, env, adapter.ClaudeCode)

	if got := contentOf(t, sharedSkill(env, "SKILL.md")); got != codexVersion {
		t.Errorf("identical copy rewritten:\n%s", got)
	}
	var out strings.Builder
	e := replaceEngine(env)
	cfg, _, err := config.Load(env.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	e.Config = cfg
	if _, err := Run(e, applyingPrompter{}, &out, Options{Check: true}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), sharedSkill(env, "SKILL.md")) {
		t.Errorf("check reports the untouched identical copy:\n%s", out.String())
	}
}

const (
	claudeGoStyle      = "---\npaths:\n  - \"**/*.go\"\n---\n## Go Style\n\nRun gofmt before committing.\n"
	antigravityGoStyle = "---\ntrigger: glob\nglobs: \"**/*.go\"\n---\n## Go Style\n\nRun gofmt and goimports.\n"
)

func differingRuleFileHome(t *testing.T, claude string) (paths.Env, string) {
	t.Helper()
	env := fiveAgentHome(t)
	path := filepath.Join(env.Home, ".claude", "rules", "go-style.md")
	addFile(t, path, claude)
	addFile(t, filepath.Join(env.Home, ".gemini", "config", "rules", "go-style.md"), antigravityGoStyle)
	return env, path
}

func TestDifferingScopedRuleFileIsReplacedInPlace(t *testing.T) {
	env, claude := differingRuleFileHome(t, claudeGoStyle)

	applyFirstRun(t, env, adapter.Antigravity)

	got := contentOf(t, claude)
	if strings.Contains(got, "Run gofmt before committing.") || !strings.Contains(got, "Run gofmt and goimports.") {
		t.Errorf("losing rule file after apply:\n%s", got)
	}
}

func TestDifferingRuleFileHoldingOtherRulesIsNotReplaced(t *testing.T) {
	env, claude := differingRuleFileHome(t, claudeGoStyle+"\n## Go Errors\n\nWrap errors.\n")

	c, _ := decideIn(t, env, &onlyPrimary{}, adapter.Antigravity)

	if got := (&doctor{e: replaceEngine(env)}).replacements(c); slices.Contains(got, claude) {
		t.Errorf("replacements %v take a file that holds another rule", got)
	}
	if style := findChoice(t, c, library.KindRule, "Go Style"); !slices.Contains(style.cand.it.Targets.Exclude, adapter.ClaudeCode) {
		t.Errorf("Go Style excludes %v, want claude-code to keep its own file", style.cand.it.Targets.Exclude)
	}
}

func TestDifferingCopyAtAPathPromptStorCannotOwnStays(t *testing.T) {
	env := fiveAgentHome(t)
	claude := filepath.Join(env.Home, ".claude", "rules", "testing.md")
	addFile(t, claude, "## Testing\n\nRun the unit tests.\n")
	addFile(t, filepath.Join(env.Home, ".codex", "AGENTS.md"), "## Testing\n\nRun every test.\n")

	applyFirstRun(t, env, adapter.Codex)

	if got := contentOf(t, claude); got != "## Testing\n\nRun the unit tests.\n" {
		t.Errorf("unowned rules file changed:\n%s", got)
	}
	if got := contentOf(t, filepath.Join(env.Home, ".claude", "CLAUDE.md")); strings.Contains(got, "Run every test.") {
		t.Errorf("claude-code got a second copy:\n%s", got)
	}
}

func TestReplacementsIgnoreUnwrittenPaths(t *testing.T) {
	env := fiveAgentHome(t)
	c, _ := decideIn(t, env, &onlyPrimary{}, adapter.ClaudeCode)

	if got := (&doctor{e: replaceEngine(env), w: &writer{w: io.Discard}}).replacements(c); len(got) != 0 {
		t.Errorf("replacements %v in a home with no differing copies", got)
	}
}
