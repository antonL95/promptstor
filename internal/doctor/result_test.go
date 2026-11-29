package doctor

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/config"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
	"github.com/antonL95/promptstor/internal/testenv"
)

const resultHome = "/home/fixture"

func storedChoice(kind library.Kind, name, id, from string) *choice {
	ch := probeChoice(kind, name, nil)
	ch.cand.it.ID = library.ID(id)
	ch.cand.tool, ch.winner, ch.cand.stored = from, from, true
	return ch
}

func delivered(path, id string, tools ...string) plan.FileChange {
	return plan.FileChange{
		Path:  filepath.Join(resultHome, path),
		Op:    plan.OpCreate,
		Units: []plan.Unit{{Tool: strings.Join(tools, ","), Path: filepath.Join(resultHome, path), Kind: manifest.UnitFile, Items: []library.ID{library.ID(id)}}},
	}
}

func resultChoices(items ...*choice) *firstRunChoices {
	return &firstRunChoices{primary: adapter.ClaudeCode, tools: []string{adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI}, items: items, home: resultHome}
}

func doneLine(result string) string {
	at := strings.Index(result, "Done.")
	if at < 0 {
		return ""
	}
	end := strings.Index(result[at:], "\n\n")
	if end < 0 {
		return result[at:]
	}
	return result[at : at+end]
}

func runFirst(t *testing.T, env paths.Env, p Prompter, opt Options) string {
	t.Helper()
	var out strings.Builder
	if _, err := Run(replaceEngine(env), p, &out, opt); err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}
	return out.String()
}

func TestResultNamesOnlyAgentsThatReceivedItems(t *testing.T) {
	t.Run("an agent that got nothing", func(t *testing.T) {
		c := resultChoices(storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode))
		route := `add "~/.gemini/promptstor.md" to context.fileName in ~/.gemini/settings.json`
		synced := engine.Plan{
			Changes:     []plan.FileChange{delivered(".claude/CLAUDE.md", "ps_R1", adapter.ClaudeCode), delivered(".codex/AGENTS.md", "ps_R1", adapter.Codex)},
			Unsupported: []adapter.Unsupported{{ItemID: "ps_R1", Name: "Reviews", Tool: adapter.GeminiCLI, Reason: route}},
		}

		result := renderResult(c, synced, "20261129T100000Z-0001")

		if got, want := doneLine(result), "Done. Claude Code and Codex now share 1 rule."; got != want {
			t.Errorf("done line %q, want %q:\n%s", got, want, result)
		}
		if !strings.Contains(flat(result), "Gemini CLI gets nothing shared: "+route+".") {
			t.Errorf("result does not say why Gemini CLI got nothing:\n%s", result)
		}
	})
	t.Run("rules blocked with no side file route", func(t *testing.T) {
		env := fiveAgentHome(t)
		agents := filepath.Join(env.Home, ".config", "opencode", "AGENTS.md")
		addFile(t, agents, "## opencode only\n\nBe brief.\n")
		linkInto(t, env, agents)
		jsonc := filepath.Join(env.Home, ".config", "opencode", "opencode.jsonc")
		addFile(t, jsonc, "{}\n")
		target := filepath.Join(env.Home, "dotfiles", "jsonc", "opencode.jsonc")
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(jsonc, target); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, jsonc); err != nil {
			t.Fatal(err)
		}

		out := runFirst(t, env, &summaryPrompter{}, Options{Primary: adapter.ClaudeCode})

		want := `: add "~/.config/opencode/promptstor.md" to instructions in ~/.config/opencode/opencode.jsonc.`
		if !regexp.MustCompile(`opencode gets [^:]*, not the rules`).MatchString(flat(out)) || !strings.Contains(flat(out), want) {
			t.Errorf("result lacks %q:\n%s", want, out)
		}
		if done := doneLine(out); strings.Contains(done, "opencode") {
			t.Errorf("the Done sentence claims sharing for opencode: %s", done)
		}
		if _, err := os.Lstat(filepath.Join(env.Home, ".config", "opencode", "promptstor.md")); err == nil {
			t.Error("a side file was written that opencode never loads")
		}
	})
}

func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestResultDoneNamesOnlyAgentsWithEveryItem(t *testing.T) {
	t.Run("partly", func(t *testing.T) {
		c := resultChoices(
			storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode),
			storedChoice(library.KindRule, "Testing", "ps_R2", adapter.ClaudeCode),
			storedChoice(library.KindSkill, "lint", "ps_S1", adapter.ClaudeCode),
		)
		everyone := []string{adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI}
		synced := engine.Plan{
			Changes: []plan.FileChange{
				delivered("a", "ps_R1", everyone...),
				delivered("b", "ps_R2", adapter.ClaudeCode, adapter.Codex),
				delivered("c", "ps_S1", everyone...),
			},
			Unsupported: []adapter.Unsupported{{ItemID: "ps_R2", Name: "Testing", Tool: adapter.GeminiCLI, Reason: "the rule is too long for Gemini CLI"}},
		}

		result := renderResult(c, synced, "")

		if got, want := doneLine(result), "Done. Claude Code and Codex now share 2 rules and 1 skill."; got != want {
			t.Errorf("done line %q, want %q:\n%s", got, want, result)
		}
		if want := "Gemini CLI gets 1 of 2 rules and 1 skill: the rule is too long for Gemini CLI."; !strings.Contains(flat(result), want) {
			t.Errorf("result lacks %q:\n%s", want, result)
		}
	})
	t.Run("a whole kind missing", func(t *testing.T) {
		c := resultChoices(
			storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode),
			storedChoice(library.KindSkill, "lint", "ps_S1", adapter.ClaudeCode),
		)
		synced := engine.Plan{
			Changes: []plan.FileChange{
				delivered("a", "ps_R1", adapter.ClaudeCode, adapter.Codex),
				delivered("c", "ps_S1", adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI),
			},
			Unsupported: []adapter.Unsupported{{ItemID: "ps_R1", Name: "Reviews", Tool: adapter.GeminiCLI, Reason: `add "~/.gemini/promptstor.md" to context.fileName in ~/.gemini/settings.json`}},
		}

		result := renderResult(c, synced, "")

		if want := `Gemini CLI gets 1 skill, not the rules: add "~/.gemini/promptstor.md" to context.fileName in ~/.gemini/settings.json.`; !strings.Contains(flat(result), want) {
			t.Errorf("result lacks %q:\n%s", want, result)
		}
	})
	t.Run("no agent got everything", func(t *testing.T) {
		c := resultChoices(
			storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode),
			storedChoice(library.KindSkill, "lint", "ps_S1", adapter.ClaudeCode),
		)
		synced := engine.Plan{Changes: []plan.FileChange{
			delivered("a", "ps_R1", adapter.ClaudeCode, adapter.Codex),
			delivered("c", "ps_S1", adapter.Codex, adapter.GeminiCLI),
		}}

		result := renderResult(c, synced, "")

		if got, want := doneLine(result), "Done. PromptStor shared 1 rule and 1 skill."; got != want {
			t.Errorf("done line %q, want %q:\n%s", got, want, result)
		}
		for _, want := range []string{"Claude Code gets 1 rule, not the skills.", "Codex gets 1 rule and 1 skill.", "Gemini CLI gets 1 skill, not the rules."} {
			if !strings.Contains(flat(result), want) {
				t.Errorf("result lacks %q:\n%s", want, result)
			}
		}
	})
}

func TestReachFallbackOnlyWhereTheSyncSaysNothing(t *testing.T) {
	skill := storedChoice(library.KindSkill, "lint", "ps_S1", adapter.ClaudeCode)
	skill.reach = []string{adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI}
	blocked := delivered(".gemini/skills/lint/SKILL.md", "ps_S1", adapter.GeminiCLI)
	blocked.Blocked = plan.ReasonEditedByHand
	got := received(engine.Plan{Changes: []plan.FileChange{delivered(".agents/skills/lint/SKILL.md", "ps_S1", adapter.ClaudeCode), blocked}})

	if !got.reached(skill, adapter.Codex) {
		t.Error("codex, which reads the shared skills folder another agent's unit wrote, is not counted")
	}
	if got.reached(skill, adapter.GeminiCLI) {
		t.Error("gemini-cli is counted though its unit is blocked")
	}
}

func TestSideFileLineSaysWhyTheRulesFileIsSkipped(t *testing.T) {
	home := t.TempDir()
	linked := filepath.Join(home, ".claude", "CLAUDE.md")
	addFile(t, filepath.Join(home, "dotfiles", "CLAUDE.md"), "rules\n")
	if err := os.MkdirAll(filepath.Dir(linked), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "dotfiles", "CLAUDE.md"), linked); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(home, ".gemini", "GEMINI.md")
	addFile(t, external, "rules\n")
	unit := func(tool, path, standsIn string) plan.FileChange {
		return plan.FileChange{Path: path, Op: plan.OpCreate, Units: []plan.Unit{{Tool: tool, Path: path, Kind: manifest.UnitFile, StandsIn: standsIn}}}
	}
	c := &firstRunChoices{home: home}
	synced := engine.Plan{Changes: []plan.FileChange{
		unit(adapter.ClaudeCode, filepath.Join(home, ".claude", "rules", "promptstor.md"), linked),
		unit(adapter.GeminiCLI, filepath.Join(home, ".gemini", "promptstor.md"), external),
	}}

	lines := flat(strings.Join(sideFileLines(c, synced), "\n"))

	for _, want := range []string{
		"Claude Code gets the shared rules from ~/.claude/rules/promptstor.md, because ~/.claude/CLAUDE.md is a symlink.",
		"Gemini CLI gets the shared rules from ~/.gemini/promptstor.md, because ~/.gemini/GEMINI.md is managed externally.",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("side file lines lack %q:\n%s", want, lines)
		}
	}
}

func TestResultLinesFitEightyColumns(t *testing.T) {
	c := resultChoices(storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode))
	long := filepath.Join(resultHome, ".config", "a-rather-long-folder-name", "with-another-long-folder-name", "AGENTS.md")
	c.blocked = []blockedFile{{path: long, reason: plan.ReasonEditedByHand}}
	c.problems = []drift.Finding{{Kind: drift.KindAckRequired, Tool: adapter.Codex, Name: "Permissions from claude-code and opencode", Detail: "deny paths cannot be expressed in Codex, so the paths stay readable"}}
	side := delivered(".claude/rules/promptstor.md", "ps_R1", adapter.ClaudeCode, adapter.Codex)
	side.Units[0].StandsIn = long
	synced := engine.Plan{
		Changes:     []plan.FileChange{side},
		Unsupported: []adapter.Unsupported{{ItemID: "ps_R1", Name: "Reviews", Tool: adapter.GeminiCLI, Reason: `add "~/.gemini/promptstor.md" to context.fileName in ~/.gemini/settings.json`}},
	}

	result := renderResult(c, synced, "20261129T100000Z-0001")

	needs := false
	for line := range strings.SplitSeq(result, "\n") {
		if n := len([]rune(line)); n > fallbackCols {
			t.Errorf("line of %d columns: %q", n, line)
		}
		if line == strings.TrimSuffix(resultNeeds, "\n") {
			needs = true
			continue
		}
		if needs && line != "" && !strings.HasPrefix(line, "  ") {
			t.Errorf("problem line without its indent: %q", line)
		}
	}
	if !strings.Contains(result, "\n    ") {
		t.Errorf("no wrapped problem line keeps a hanging indent:\n%s", result)
	}
}

func TestResultGolden(t *testing.T) {
	rule := storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode)
	skill := storedChoice(library.KindSkill, "release-notes", "ps_S1", adapter.Codex)
	deny := storedChoice(library.KindPermission, "rm -rf", "ps_D1", adapter.ClaudeCode)
	c := resultChoices(rule, skill, deny)
	c.problems = []drift.Finding{{Kind: drift.KindAckRequired, Tool: adapter.GeminiCLI, Name: "rm -rf", Detail: "deny commands cannot be expressed"}}
	c.home = t.TempDir()
	standsIn := filepath.Join(c.home, ".claude", "CLAUDE.md")
	addFile(t, filepath.Join(c.home, "dotfiles", "CLAUDE.md"), "rules\n")
	addFile(t, filepath.Join(c.home, ".claude", "rules", "keep.md"), "rules\n")
	if err := os.Symlink(filepath.Join(c.home, "dotfiles", "CLAUDE.md"), standsIn); err != nil {
		t.Fatal(err)
	}
	sidePath := filepath.Join(c.home, ".claude", "rules", "promptstor.md")
	side := plan.FileChange{Path: sidePath, Op: plan.OpCreate, Units: []plan.Unit{{Tool: adapter.ClaudeCode, Path: sidePath, Kind: manifest.UnitFile, Items: []library.ID{"ps_R1"}, StandsIn: standsIn}}}
	synced := engine.Plan{
		Changes: []plan.FileChange{
			side,
			delivered(".codex/AGENTS.md", "ps_R1", adapter.Codex),
			delivered(".agents/skills/release-notes/SKILL.md", "ps_S1", adapter.Codex, adapter.GeminiCLI),
			delivered(".claude/skills/release-notes/SKILL.md", "ps_S1", adapter.ClaudeCode),
			delivered(".claude/settings.json", "ps_D1", adapter.ClaudeCode),
			delivered(".codex/rules/promptstor.rules", "ps_D1", adapter.Codex),
		},
		Unsupported: []adapter.Unsupported{
			{ItemID: "ps_R1", Name: "Reviews", Tool: adapter.GeminiCLI, Reason: `add "~/.gemini/promptstor.md" to context.fileName in ~/.gemini/settings.json`},
			{ItemID: "ps_D1", Name: "rm -rf", Tool: adapter.GeminiCLI, Reason: "deny commands cannot be expressed", Blocking: true},
		},
	}

	testenv.Golden(t, filepath.Join("testdata", "golden", "result.txt"), []byte(renderResult(c, synced, "20261129T100000Z-0001")))
}

func TestResultWithOneAgentSharesNothing(t *testing.T) {
	c := resultChoices(storedChoice(library.KindRule, "Commits", "ps_R1", adapter.Codex), storedChoice(library.KindSkill, "lint", "ps_S1", adapter.Codex))
	c.tools, c.primary = []string{adapter.Codex}, adapter.Codex
	synced := engine.Plan{Changes: []plan.FileChange{delivered(".codex/AGENTS.md", "ps_R1", adapter.Codex)}}

	result := renderResult(c, synced, "20261129T100000Z-0001")

	if got, want := doneLine(result), "Done. Only Codex was found, so nothing is shared yet. Its 1 rule and 1 skill are\nnow in the library."; got != want {
		t.Errorf("done line %q, want %q", got, want)
	}
	if strings.Contains(result, "Try it") {
		t.Errorf("a single agent gets a Try it hint:\n%s", result)
	}
}

func TestResultCountsOnlyWhatWasStoredAndSynced(t *testing.T) {
	stored := storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode)
	dropped := storedChoice(library.KindRule, "Dropped", "ps_R2", adapter.ClaudeCode)
	dropped.cand.drop = true
	unstored := storedChoice(library.KindSkill, "lint", "ps_S1", adapter.ClaudeCode)
	unstored.cand.stored = false
	lonely := storedChoice(library.KindSkill, "solo", "ps_S2", adapter.ClaudeCode)
	c := resultChoices(stored, dropped, unstored, lonely)
	everyone := []string{adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI}
	synced := engine.Plan{Changes: []plan.FileChange{
		delivered("a", "ps_R1", everyone...),
		delivered("b", "ps_R2", everyone...),
		delivered("c", "ps_S1", everyone...),
		delivered("d", "ps_S2", adapter.ClaudeCode),
	}}

	result := renderResult(c, synced, "")

	if got, want := doneLine(result), "Done. Claude Code, Codex and Gemini CLI now share 1 rule."; got != want {
		t.Errorf("done line %q, want %q:\n%s", got, want, result)
	}
}

func TestResultTryItPointsAtAnotherAgent(t *testing.T) {
	t.Run("rendered", func(t *testing.T) {
		rule := storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode)
		skill := storedChoice(library.KindSkill, "lint", "ps_S1", adapter.Codex)
		c := resultChoices(skill, rule)
		synced := engine.Plan{Changes: []plan.FileChange{
			delivered("a", "ps_R1", adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI),
			delivered("b", "ps_S1", adapter.ClaudeCode, adapter.Codex),
		}}

		result := renderResult(c, synced, "20261129T100000Z-0001")

		for _, want := range []string{
			"Try it: ask Codex \"what are my rules for Reviews?\"\n",
			"Undo everything: promptstor restore 20261129T100000Z-0001\n",
			"Details: promptstor status\n",
		} {
			if !strings.Contains(result, want) {
				t.Errorf("result lacks %q:\n%s", want, result)
			}
		}
	})
	t.Run("first run", func(t *testing.T) {
		env := summaryHome(t)

		out := runFirst(t, env, &summaryPrompter{}, Options{Primary: adapter.Codex})

		at := strings.Index(out, "Try it: ask ")
		if at < 0 {
			t.Fatalf("no Try it line:\n%s", out)
		}
		line := out[at : at+strings.Index(out[at:], "\n")]
		if strings.HasPrefix(line, "Try it: ask Codex ") {
			t.Errorf("the hint points at the primary the item came from: %s", line)
		}
	})
}

func TestResultListsProblemsAfterDone(t *testing.T) {
	t.Run("rendered", func(t *testing.T) {
		c := resultChoices(storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode))
		c.blocked = []blockedFile{
			{path: filepath.Join(resultHome, ".codex", "AGENTS.md"), reason: plan.ReasonEditedByHand},
			{path: filepath.Join(resultHome, ".gemini", "GEMINI.md"), reason: plan.ReasonSymlinked + "/elsewhere"},
		}
		c.problems = []drift.Finding{
			{Kind: drift.KindAckRequired, Tool: adapter.Codex, Name: "Permissions", Detail: "deny paths cannot be expressed"},
			{Kind: drift.KindLeftBehind, Tool: adapter.ClaudeCode, Name: "Reviews", Path: filepath.Join(resultHome, ".claude", "CLAUDE.md"), Detail: "PromptStor's part of this file is still there"},
			{Kind: drift.KindSymlinked, Tool: adapter.GeminiCLI, Path: filepath.Join(resultHome, ".gemini", "GEMINI.md")},
		}
		synced := engine.Plan{Changes: []plan.FileChange{
			delivered("a", "ps_R1", adapter.ClaudeCode, adapter.Codex),
			{Path: filepath.Join(resultHome, ".codex", "config.toml"), Blocked: plan.ReasonConflict + "two owners"},
		}}

		result := renderResult(c, synced, "")

		done := strings.Index(result, "Done.")
		needs := strings.Index(result, "Needs you, run promptstor doctor:\n")
		if done < 0 || needs < done {
			t.Fatalf("problems are not listed after Done:\n%s", result)
		}
		problems := strings.Split(strings.TrimRight(result[needs:], "\n"), "\n")[1:]
		want := []string{
			"  ~/.codex/AGENTS.md is blocked (edited by hand)",
			"  ~/.codex/config.toml is blocked (shared file conflict: two owners)",
			"  Claude Code: Reviews in ~/.claude/CLAUDE.md: PromptStor's part of this file",
			"    is still there",
			"  Codex: Permissions: deny paths cannot be expressed",
		}
		if !slices.Equal(problems, want) {
			t.Errorf("problems\n%s\nwant\n%s", strings.Join(problems, "\n"), strings.Join(want, "\n"))
		}
	})
	t.Run("pending acknowledgement of an agent the summary hid", func(t *testing.T) {
		env := fiveAgentHome(t)
		addFile(t, filepath.Join(env.Home, ".claude", "settings.json"), "{\n  \"permissions\": {\n    \"deny\": [\"Bash(rm:*)\", \"Read(~/.ssh/**)\"]\n  }\n}\n")
		p := &summaryPrompter{}

		out := runFirst(t, env, p, Options{Primary: adapter.ClaudeCode})

		e := replaceEngine(env)
		cfg, _, err := config.Load(env.ConfigFile())
		if err != nil {
			t.Fatal(err)
		}
		if e.Acks, err = policy.LoadAcks(env.AcksPath()); err != nil {
			t.Fatal(err)
		}
		e.Config = cfg
		r, err := drift.Check(e, "")
		if err != nil {
			t.Fatal(err)
		}
		done := strings.Index(out, "Done.")
		for _, f := range r.Findings {
			if !f.Kind.BlocksClean() {
				continue
			}
			line := agentName(f.Tool) + ": " + f.Name
			if at := strings.Index(out, line); at < done {
				t.Errorf("%s finding %q is not listed after Done:\n%s", f.Kind, line, out)
			}
		}
	})
}

type refusingPrompter struct{ asked []string }

func (p *refusingPrompter) Select(q string, _ []string, _ int) (int, error) {
	p.asked = append(p.asked, q)
	return 0, errors.New("asked")
}

func (p *refusingPrompter) MultiSelect(q string, _ []string, _ []int) ([]int, error) {
	p.asked = append(p.asked, q)
	return nil, errors.New("asked")
}

func (p *refusingPrompter) Confirm(q string, _ bool) (bool, error) {
	p.asked = append(p.asked, q)
	return false, errors.New("asked")
}

func (p *refusingPrompter) Pick(q string, _ []PickRow) ([]int, error) {
	p.asked = append(p.asked, q)
	return nil, errors.New("asked")
}

func TestYesPrintsSummaryAndResultWithoutPrompts(t *testing.T) {
	env := summaryHome(t)
	p := &refusingPrompter{}

	out := runFirst(t, env, p, Options{Yes: true})

	if len(p.asked) > 0 {
		t.Errorf("--yes asked %q", p.asked)
	}
	summary, done := strings.Index(out, summaryTitle), strings.Index(out, "\nDone. ")
	if summary < 0 || done < summary {
		t.Errorf("--yes does not print the summary, then the result:\n%s", out)
	}
	cfg, found, err := config.Load(env.ConfigFile())
	if err != nil || !found || cfg.Primary != adapter.ClaudeCode {
		t.Errorf("config %+v found %v: %v", cfg, found, err)
	}
}

func TestDryRunStopsAfterSummary(t *testing.T) {
	for _, details := range []bool{false, true} {
		env := summaryHome(t)
		before := testenv.TreeHash(t, env.Home)

		out := runFirst(t, env, &summaryPrompter{}, Options{DryRun: true, Details: details, Primary: adapter.Codex})

		if after := testenv.TreeHash(t, env.Home); after != before {
			t.Errorf("details %v: --dry-run changed the home", details)
		}
		if !strings.Contains(out, summaryTitle) || !strings.HasSuffix(out, "dry run: nothing was written\n") {
			t.Errorf("details %v: output:\n%s", details, out)
		}
		if previewed := strings.Contains(out, "Preview of the first sync"); previewed != details {
			t.Errorf("details %v: preview shown %v:\n%s", details, previewed, out)
		}
		if strings.Contains(out, "Done.") {
			t.Errorf("details %v: a dry run prints a result:\n%s", details, out)
		}
	}
}

func TestFirstRunHidesTheLongOutputUnlessDetails(t *testing.T) {
	for _, details := range []bool{false, true} {
		env := summaryHome(t)

		out := runFirst(t, env, &summaryPrompter{}, Options{Details: details, Primary: adapter.Codex})

		for _, long := range []string{"How your tools differ", "\nwrote ~/", "moved rules out of ~/"} {
			if shown := strings.Contains(out, long); shown != details {
				t.Errorf("details %v: %q shown %v:\n%s", details, long, shown, out)
			}
		}
		if !strings.Contains(out, "PromptStor found 5 coding agents: Claude Code, Codex, Gemini CLI, opencode and Antigravity.\n") {
			t.Errorf("details %v: no found line:\n%s", details, out)
		}
	}
}

func TestJSONKeepsFieldsAndAddsSummaryCounts(t *testing.T) {
	env := partlyDenyHome(t)
	var out strings.Builder

	if _, err := Run(replaceEngine(env), &refusingPrompter{}, &out, Options{JSON: true, Yes: true, Primary: adapter.ClaudeCode}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}

	var doc struct {
		Tools       []json.RawMessage `json:"tools"`
		Comparison  []json.RawMessage `json:"comparison"`
		Planned     []json.RawMessage `json:"planned"`
		Blocked     []json.RawMessage `json:"blocked"`
		Unsupported []json.RawMessage `json:"unsupported"`
		Summary     *struct {
			Shared    map[string]int `json:"shared"`
			Kept      map[string]int `json:"kept"`
			Different int            `json:"different"`
			LeftAlone int            `json:"left_alone"`
		} `json:"summary"`
		Denies []struct {
			Name         string   `json:"name"`
			Acknowledged []string `json:"acknowledged"`
		} `json:"denies"`
	}
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatalf("decode: %v\n%s", err, out.String())
	}
	if doc.Tools == nil || doc.Comparison == nil || doc.Planned == nil || doc.Blocked == nil || doc.Unsupported == nil {
		t.Errorf("a field is missing:\n%s", out.String())
	}
	if doc.Summary == nil || doc.Summary.Shared["deny"] == 0 || doc.Summary.Shared["rule"] == 0 {
		t.Fatalf("summary counts %+v:\n%s", doc.Summary, out.String())
	}
	at := slices.IndexFunc(doc.Denies, func(d struct {
		Name         string   `json:"name"`
		Acknowledged []string `json:"acknowledged"`
	}) bool {
		return slices.Contains(d.Acknowledged, adapter.Codex)
	})
	if at < 0 {
		t.Fatalf("no shared deny acknowledges codex: %+v", doc.Denies)
	}
	acks, err := policy.LoadAcks(env.AcksPath())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(acks.List, func(a policy.Ack) bool { return a.Tool == adapter.Codex }) {
		t.Errorf("--json did not record the codex acknowledgement it reports: %+v", acks.List)
	}
}

func TestJSONAcknowledgesOnlySourcesAndAgentsThatFallShort(t *testing.T) {
	env := fiveAgentHome(t)
	addFile(t, filepath.Join(env.Home, ".claude", "settings.json"), "{\n  \"permissions\": {\n    \"deny\": [\"Bash(rm:*)\", \"Read(~/.ssh/**)\"]\n  }\n}\n")
	d := summaryDoctor(env, &refusingPrompter{}, Options{JSON: true, Yes: true, Primary: adapter.ClaudeCode})
	s := &firstRunState{}
	if _, err := d.firstRun(s); err != nil {
		t.Fatal(err)
	}

	_, denies := d.summaryDocument(s.choices)

	acks, err := policy.LoadAcks(env.AcksPath())
	if err != nil {
		t.Fatal(err)
	}
	enforcing := 0
	for _, ch := range s.choices.items {
		if !sharedDeny(ch) || !ch.cand.stored {
			continue
		}
		want := union(ch.cand.sources, union(ch.partly, ch.unsupported))
		at := slices.IndexFunc(denies, func(deny denyJSON) bool { return deny.Item == ch.cand.it.ID })
		if at < 0 || !slices.Equal(denies[at].Acknowledged, want) {
			t.Errorf("%s acknowledged %v, want %v", ch.cand.it.Name, denies, want)
		}
		hash := library.ContentHash(ch.cand.it)
		for _, tool := range ch.reach {
			if slices.Contains(want, tool) {
				continue
			}
			enforcing++
			if acks.Has(ch.cand.it.ID, tool, hash) {
				t.Errorf("%s is acknowledged for %s, which enforces it fully", ch.cand.it.Name, tool)
			}
		}
	}
	if enforcing == 0 {
		t.Fatal("the fixture has no agent that enforces a shared deny fully, so over acknowledging goes unseen")
	}
}

func TestPathsUnderHomePrintWithTilde(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"/home/fixture/.claude/CLAUDE.md", "~/.claude/CLAUDE.md"},
		{"/home/fixture", "~"},
		{"/home/fixtures/x", "/home/fixtures/x"},
		{"/etc/hosts", "/etc/hosts"},
	} {
		if got := displayPath(resultHome, tc.path); got != tc.want {
			t.Errorf("displayPath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
	env := summaryHome(t)
	linkInto(t, env, filepath.Join(env.Home, ".codex", "AGENTS.md"))

	out := runFirst(t, env, &summaryPrompter{}, Options{Details: true, Primary: adapter.Codex})

	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++") {
			continue
		}
		if strings.Contains(line, env.Home) {
			t.Errorf("line prints the home folder in full: %s", line)
		}
	}
}

func TestResultSaysWhereASymlinkedAgentGetsItsRules(t *testing.T) {
	env := fiveAgentHome(t)
	claude := filepath.Join(env.Home, ".claude", "CLAUDE.md")
	addFile(t, claude, "## Reviews\n\nAsk for a second reviewer.\n")
	linkInto(t, env, claude)

	out := runFirst(t, env, &summaryPrompter{}, Options{Primary: adapter.Codex})

	want := "Claude Code gets the shared rules from ~/.claude/rules/promptstor.md, because ~/.claude/CLAUDE.md is a symlink."
	if !strings.Contains(flat(out), want) {
		t.Errorf("result lacks %q:\n%s", want, out)
	}
}

func TestStatusListsReplacedFilesAndWhatTheSummaryCut(t *testing.T) {
	env := differingSkillHome(t)
	cfg := applyFirstRun(t, env, adapter.Codex)
	if len(cfg.Replaced) == 0 {
		t.Fatalf("config records no replaced files: %+v", cfg)
	}
	e := replaceEngine(env)
	e.Config = cfg

	lines, err := Status(e, "")
	if err != nil {
		t.Fatal(err)
	}

	text := strings.Join(lines, "\n")
	for _, path := range []string{claudeSkill(env, "SKILL.md"), claudeSkill(env, "checklist.md")} {
		want := "replaced on the first run: " + displayPath(env.Home, path) + " (the original is in snapshot " + cfg.FirstRunSnapshot + ")"
		if !strings.Contains(text, want) {
			t.Errorf("status lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "Codex: ") {
		t.Errorf("status names no agent facts:\n%s", text)
	}
}

func TestRemovingAReplacedItemNamesTheFirstRunSnapshot(t *testing.T) {
	env := differingSkillHome(t)
	cfg := applyFirstRun(t, env, adapter.Codex)
	skill, found := findItem(t, env, library.KindSkill, "testing")
	if !found {
		t.Fatal("the skill is not in the library")
	}
	path, err := library.ItemPath(env.LibraryDir(), skill)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	e := replaceEngine(env)
	e.Config = cfg
	p, err := e.Plan("", plan.Options{})
	if err != nil {
		t.Fatal(err)
	}

	notes := ReplacedOriginals(e, p)

	want := displayPath(env.Home, claudeSkill(env, "SKILL.md")) + " was replaced on the first run; the original is in snapshot " + cfg.FirstRunSnapshot
	if !slices.Contains(notes, want) {
		t.Errorf("notes %q lack %q", notes, want)
	}
}

func findItem(t *testing.T, env paths.Env, kind library.Kind, name string) (library.Item, bool) {
	t.Helper()
	items, err := library.LoadLayer(env.LibraryDir(), library.LayerPersonal, library.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(items, func(it library.Item) bool { return it.Kind == kind && it.Name == name })
	if at < 0 {
		return library.Item{}, false
	}
	return items[at], true
}
