package doctor

import (
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
)

func claudeAndOpencode(t *testing.T) (*doctor, *firstRunState) {
	t.Helper()
	d := summaryDoctor(summaryHome(t), &summaryPrompter{}, Options{Primary: adapter.ClaudeCode, Tools: []string{adapter.ClaudeCode, adapter.OpenCode}})
	s := &firstRunState{found: d.detect()}
	if err := d.discover(s); err != nil {
		t.Fatal(err)
	}
	if err := d.settle(s); err != nil {
		t.Fatal(err)
	}
	return d, s
}

func tickedHookRow(t *testing.T, d *doctor, s *firstRunState) string {
	t.Helper()
	opts := listAndToggle(t, d, s, library.KindHook, keepTicks)
	if len(opts) != 1 {
		t.Fatalf("hooks list %q", opts)
	}
	_, ticked, _ := SplitOption(opts[0])
	return ticked
}

func TestSharedHookShowsTheAgentThatHasNoHooks(t *testing.T) {
	d, s := claudeAndOpencode(t)
	const row = "Claude Code → all agents but opencode"

	if got := tickedHookRow(t, d, s); got != row {
		t.Errorf("preview of the unticked hook reads %q, want %q", got, row)
	}

	s.share = map[string]bool{choicesOfKind(s, library.KindHook)[0].key: true}
	if err := d.resettle(s); err != nil {
		t.Fatal(err)
	}
	v := summaryView(s.choices)

	at := slices.IndexFunc(v.Grid.Kinds, func(r GridRow) bool { return r.Label == "Hooks" })
	if at < 0 {
		t.Fatalf("no Hooks row in %+v", v.Grid)
	}
	if cells := v.Grid.Kinds[at].Cells; !slices.Equal(cells, []GridCell{{Has: 1}, {Cannot: 1}}) {
		t.Errorf("hook cells %+v", cells)
	}
	if !slices.ContainsFunc(v.Gains, func(line string) bool {
		return strings.HasPrefix(line, "opencode") && strings.Contains(line, "cannot take") && strings.Contains(line, "1 hook")
	}) {
		t.Errorf("gains lines %q", v.Gains)
	}
	if !slices.ContainsFunc(v.Notes, func(line string) bool { return strings.HasPrefix(line, "opencode: cannot use 1 hook") }) {
		t.Errorf("notes %q", v.Notes)
	}
	if got := tickedHookRow(t, d, s); got != row {
		t.Errorf("ticked hook reads %q, want %q", got, row)
	}
}

func listedRows(t *testing.T, c *firstRunChoices) (ticked, unticked []string) {
	t.Helper()
	p := &togglingPrompter{toggle: keepTicks}
	d := summaryDoctor(fiveAgentHome(t), p, Options{})
	if err := d.changeList(&firstRunState{choices: c}, "Rules", c.items, nil); err != nil {
		t.Fatal(err)
	}
	for _, opt := range p.opts {
		_, to, stays := SplitOption(opt)
		ticked, unticked = append(ticked, to), append(unticked, stays)
	}
	return ticked, unticked
}

func TestDifferingRowNamesOnlyTheAgentWhoseVersionIsUsed(t *testing.T) {
	claude, codex, gemini := adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI
	all := []string{claude, codex, gemini}
	plain := gridChoice(library.KindRule, "plain", GroupDifferent, []string{codex, claude}, all)
	plain.winner = claude
	winnerKeeps := gridChoice(library.KindRule, "winner keeps", GroupDifferent, []string{codex, claude}, all)
	winnerKeeps.winner = codex
	winnerKeeps.kept = map[string]string{codex: keptOwnFile, claude: keptOwnFile}
	loserKeeps := gridChoice(library.KindRule, "loser keeps", GroupDifferent, []string{codex, claude}, all)
	loserKeeps.winner = codex
	loserKeeps.kept = map[string]string{claude: keptOwnFile}

	ticked, unticked := listedRows(t, &firstRunChoices{primary: codex, tools: all, items: []*choice{plain, winnerKeeps, loserKeeps}})

	want := []string{
		"Claude Code → all agents",
		"Codex → all other agents; Claude Code keeps its own",
		"Codex → all agents; Claude Code keeps its own",
	}
	if !slices.Equal(ticked, want) {
		t.Errorf("ticked\n%q\nwant\n%q", ticked, want)
	}
	if unticked[0] != "stays in Codex and Claude Code only" {
		t.Errorf("unticked reads %q", unticked[0])
	}
}

func TestOneSelectedAgentIsNeverToldAboutAllAgents(t *testing.T) {
	codex := adapter.Codex
	shared := gridChoice(library.KindRule, "shared", GroupShared, []string{codex}, []string{codex})
	shared.winner = codex
	own := gridChoice(library.KindRule, "own", GroupShared, []string{codex}, []string{codex})
	own.winner, own.kept = codex, map[string]string{codex: keptOwnFile}

	ticked, unticked := listedRows(t, &firstRunChoices{primary: codex, tools: []string{codex}, items: []*choice{shared, own}})

	if want := []string{"Codex only", "Codex only"}; !slices.Equal(ticked, want) {
		t.Errorf("ticked %q, want %q", ticked, want)
	}
	if want := []string{"stays in Codex only", "stays in Codex only"}; !slices.Equal(unticked, want) {
		t.Errorf("unticked %q, want %q", unticked, want)
	}
}

func TestAgentsAfterButFollowTheGridColumnOrder(t *testing.T) {
	claude, codex, gemini := adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI
	row := gridChoice(library.KindRule, "row", GroupShared, []string{gemini}, []string{gemini})
	row.winner, row.unsupported = gemini, []string{claude, codex}

	ticked, _ := listedRows(t, &firstRunChoices{primary: codex, tools: []string{claude, codex, gemini}, items: []*choice{row}})

	if want := []string{"Gemini CLI → all agents but Codex and Claude Code"}; !slices.Equal(ticked, want) {
		t.Errorf("ticked %q, want %q", ticked, want)
	}
}
