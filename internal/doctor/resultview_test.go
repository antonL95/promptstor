package doctor

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/plan"
)

type resultCapture struct {
	*summaryPrompter
	results []ResultView
}

func (p *resultCapture) Intro([]string) {}

func (p *resultCapture) Progress(_ string, _ bool, run func() error) error { return run() }

func (p *resultCapture) Summary(_ SummaryView, actions []string, _ int) (int, error) {
	return max(slices.Index(actions, "Apply"), 0), nil
}

func (p *resultCapture) Review([]DiffView) ([]int, error) { return nil, errAsked }

func (p *resultCapture) Result(v ResultView) { p.results = append(p.results, v) }

func (p *resultCapture) Drift(DriftView, []string, int) (int, error) { return 0, errAsked }

func (p *resultCapture) Decide(DecisionView, []string, int) (int, error) { return 0, errAsked }

func (p *resultCapture) Ready(SyncView, []string, int) (int, error) { return 0, errAsked }

func (p *resultCapture) Synced(SyncedView) {}

func maintainerHome(t *testing.T) paths.Env {
	t.Helper()
	env := fiveAgentHome(t)
	for _, own := range []struct{ path, title string }{
		{filepath.Join(env.Home, ".claude", "CLAUDE.md"), "Claude habits"},
		{filepath.Join(env.Home, ".gemini", "GEMINI.md"), "Gemini habits"},
		{filepath.Join(env.Home, ".config", "opencode", "AGENTS.md"), "opencode habits"},
	} {
		addFile(t, own.path, "## "+own.title+"\n\nBe brief.\n")
		linkInto(t, env, own.path)
	}
	return env
}

func agentNamed(t *testing.T, v ResultView, name string) ResultAgent {
	t.Helper()
	at := slices.IndexFunc(v.Agents, func(a ResultAgent) bool { return a.Name == name })
	if at < 0 {
		t.Fatalf("no agent %s in %+v", name, v.Agents)
	}
	return v.Agents[at]
}

func TestResultViewMaintainerShape(t *testing.T) {
	p := &resultCapture{summaryPrompter: &summaryPrompter{}}

	out := runFirst(t, maintainerHome(t), p, Options{Primary: adapter.ClaudeCode})

	if len(p.results) != 1 {
		t.Fatalf("Result was called %d times:\n%s", len(p.results), out)
	}
	v := p.results[0]
	var names []string
	for _, a := range v.Agents {
		names = append(names, a.Name)
		if a.Primary != (a.Name == "Claude Code") {
			t.Errorf("%s primary %v", a.Name, a.Primary)
		}
	}
	if want := []string{"Claude Code", "Codex", "Gemini CLI", "opencode", "Antigravity"}; !slices.Equal(names, want) {
		t.Errorf("agents %v, want %v", names, want)
	}
	for name, note := range map[string]string{
		"Claude Code": "via ~/.claude/rules/promptstor.md",
		"Gemini CLI":  "via ~/.gemini/promptstor.md",
		"opencode":    "via ~/.config/opencode/promptstor.md",
	} {
		a := agentNamed(t, v, name)
		if a.Partial || a.Note != note || a.Got != "2 rules · 1 skill · 1 command · 2 denies" {
			t.Errorf("%s: %+v, want note %q", name, a, note)
		}
	}
	antigravity := agentNamed(t, v, "Antigravity")
	if !antigravity.Partial || antigravity.Got != "1 of 2 rules, 1 skill, 1 command and 2 denies" ||
		!strings.Contains(antigravity.Note, "memory file, which is behind a symlink") || strings.HasSuffix(antigravity.Note, ".") {
		t.Errorf("Antigravity: %+v", antigravity)
	}
	if v.Headline != "" {
		t.Errorf("three agents share everything, yet the headline is %q", v.Headline)
	}
	if !strings.HasPrefix(v.TryIt, "ask ") || v.Snapshot == "" || v.CodexHooks {
		t.Errorf("view %+v", v)
	}
	if strings.Contains(out, "Done.") || strings.Contains(out, "Undo everything") {
		t.Errorf("the plain result is printed beside the presenter's:\n%s", out)
	}
}

func problemResult() (*firstRunChoices, engine.Plan) {
	c := resultChoices(
		storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode),
		storedChoice(library.KindSkill, "release-notes", "ps_S1", adapter.Codex),
	)
	c.primary = adapter.GeminiCLI
	c.blocked = []blockedFile{{path: filepath.Join(resultHome, ".codex", "AGENTS.md"), reason: plan.ReasonEditedByHand}}
	c.problems = []drift.Finding{{Kind: drift.KindAckRequired, Tool: adapter.GeminiCLI, Name: "rm -rf", Detail: "deny commands cannot be expressed"}}
	side := filepath.Join(resultHome, ".claude", "rules", "promptstor.md")
	synced := engine.Plan{Changes: []plan.FileChange{
		{Path: side, Op: plan.OpCreate, Units: []plan.Unit{{Tool: adapter.ClaudeCode, Path: side, Kind: manifest.UnitFile, Items: []library.ID{"ps_R1"}, StandsIn: filepath.Join(resultHome, ".claude", "CLAUDE.md")}}},
		delivered("b", "ps_R1", adapter.Codex, adapter.GeminiCLI),
		delivered("c", "ps_S1", adapter.ClaudeCode, adapter.Codex),
	}}
	return c, synced
}

func TestResultViewFactsMatchRenderResult(t *testing.T) {
	c, synced := problemResult()

	v := resultView(c, synced, "20261129T100000Z-0001")
	plain := flat(renderResult(c, synced, "20261129T100000Z-0001"))

	facts := []string{v.Snapshot, v.TryIt}
	for _, a := range v.Agents {
		facts = append(facts, a.Name)
	}
	facts = append(facts, v.Problems...)
	if len(v.Agents) != 3 || v.TryIt == "" || len(v.Problems) != 2 {
		t.Fatalf("view %+v", v)
	}
	for _, fact := range facts {
		if !strings.Contains(plain, flat(fact)) {
			t.Errorf("renderResult lacks %q:\n%s", fact, plain)
		}
	}
}

func TestResultViewListsThePrimaryFirst(t *testing.T) {
	c, synced := problemResult()

	v := resultView(c, synced, "")

	var names []string
	for _, a := range v.Agents {
		names = append(names, a.Name)
	}
	if want := []string{"Gemini CLI", "Claude Code", "Codex"}; !slices.Equal(names, want) {
		t.Errorf("agents %v, want %v", names, want)
	}
	gemini := v.Agents[0]
	if !gemini.Primary || !gemini.Partial || gemini.Got != "1 rule, not the skills" || gemini.Note != "" {
		t.Errorf("Gemini CLI %+v", gemini)
	}
}

func TestResultViewKeepsTheReasonAndTheSideFileOfOneAgent(t *testing.T) {
	c, synced := problemResult()
	c.items = append(c.items, storedChoice(library.KindRule, "Testing", "ps_R2", adapter.Codex))
	synced.Changes = append(synced.Changes, delivered("d", "ps_R2", adapter.Codex, adapter.GeminiCLI))
	synced.Unsupported = []adapter.Unsupported{{ItemID: "ps_R2", Name: "Testing", Tool: adapter.ClaudeCode, Reason: "the rule is too long."}}

	v := resultView(c, synced, "")

	claude := agentNamed(t, v, "Claude Code")
	if want := "the rule is too long · via ~/.claude/rules/promptstor.md"; !claude.Partial || claude.Note != want {
		t.Errorf("Claude Code %+v, want note %q", claude, want)
	}
}

func TestResultViewClaimsNoSharingThatDidNotHappen(t *testing.T) {
	rule := func() *choice { return storedChoice(library.KindRule, "Reviews", "ps_R1", adapter.ClaudeCode) }
	t.Run("one agent", func(t *testing.T) {
		c := resultChoices(rule())
		c.tools = []string{adapter.ClaudeCode}

		v := resultView(c, engine.Plan{Changes: []plan.FileChange{delivered("a", "ps_R1", adapter.ClaudeCode)}}, "")

		if !strings.HasPrefix(v.Headline, "Done. Only Claude Code was found") {
			t.Errorf("headline %q", v.Headline)
		}
		if got := v.Agents[0]; got.Got != "" || got.Partial {
			t.Errorf("a single agent shares nothing, got %+v", got)
		}
	})
	t.Run("nothing shared", func(t *testing.T) {
		v := resultView(resultChoices(rule()), engine.Plan{Changes: []plan.FileChange{delivered("a", "ps_R1", adapter.ClaudeCode)}}, "")

		if v.Headline != "Done. Nothing is shared yet." {
			t.Errorf("headline %q", v.Headline)
		}
		if len(v.Agents) != 0 {
			t.Errorf("agents that received nothing are listed: %+v", v.Agents)
		}
	})
	t.Run("no two agents got everything", func(t *testing.T) {
		c := resultChoices(rule(), storedChoice(library.KindSkill, "lint", "ps_S1", adapter.ClaudeCode))

		v := resultView(c, engine.Plan{Changes: []plan.FileChange{
			delivered("a", "ps_R1", adapter.ClaudeCode, adapter.Codex),
			delivered("b", "ps_S1", adapter.Codex, adapter.GeminiCLI),
		}}, "")

		if v.Headline != "Done. PromptStor shared 1 rule and 1 skill." {
			t.Errorf("headline %q", v.Headline)
		}
	})
	t.Run("an agent that got nothing", func(t *testing.T) {
		synced := engine.Plan{
			Changes:     []plan.FileChange{delivered("a", "ps_R1", adapter.ClaudeCode, adapter.Codex)},
			Unsupported: []adapter.Unsupported{{ItemID: "ps_R1", Name: "Reviews", Tool: adapter.GeminiCLI, Reason: "no rules file is read."}},
		}

		v := resultView(resultChoices(rule()), synced, "")

		want := ResultAgent{Name: "Gemini CLI", Partial: true, Got: "nothing shared", Note: "no rules file is read"}
		if got := agentNamed(t, v, "Gemini CLI"); got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
		if want := "Done. Claude Code and Codex now share 1 rule."; v.Headline != want {
			t.Errorf("headline %q, want %q", v.Headline, want)
		}
	})
}

func TestResultViewCarriesTheCodexHooksNote(t *testing.T) {
	hooks := plan.FileChange{Path: "/h", Op: plan.OpUpdate, Units: []plan.Unit{{Tool: adapter.Codex, Key: codexHooksPrefix + ".x"}}}

	if v := resultView(resultChoices(), engine.Plan{Changes: []plan.FileChange{hooks}}, ""); !v.CodexHooks {
		t.Error("changed Codex hooks are not carried")
	}
}
