package doctor

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/paths"
)

func differentChoice(name, winner string, reach []string) *choice {
	ch := probeChoice(library.KindSubagent, name, reach)
	ch.group, ch.winner = GroupDifferent, winner
	return ch
}

func TestDifferentRowAndReviewCountAgree(t *testing.T) {
	both := []string{adapter.ClaudeCode, adapter.Codex}
	c := &firstRunChoices{primary: adapter.Codex, tools: both, items: []*choice{
		differentChoice("reached", adapter.Codex, both),
		differentChoice("unreachable", adapter.ClaudeCode, nil),
	}}

	summary, options := renderSummary(c), summaryOptions(c)

	if want := "1 item, Codex's version replaces the others"; !strings.Contains(summary, want) {
		t.Errorf("summary lacks %q:\n%s", want, summary)
	}
	if !slices.Contains(options, "Review the 1 difference") {
		t.Errorf("options %q disagree with the row:\n%s", options, summary)
	}

	c.items = c.items[1:]
	summary, options = renderSummary(c), summaryOptions(c)

	if strings.Contains(summary, groupLabels[GroupDifferent]) || slices.ContainsFunc(options, func(o string) bool { return strings.HasPrefix(o, "Review") }) {
		t.Errorf("an unreachable difference is offered, options %q:\n%s", options, summary)
	}
}

type titledPrompter struct {
	summaryPrompter
	titles []string
}

func (p *titledPrompter) MultiSelect(q string, opts []string, defs []int) ([]int, error) {
	p.titles = append(p.titles, q)
	return p.summaryPrompter.MultiSelect(q, opts, defs)
}

func changeOnce(t *testing.T, env paths.Env, primary string) (*titledPrompter, *firstRunState) {
	t.Helper()
	p := &titledPrompter{replies: []string{"Change what is shared", "Apply"}}
	d, s := settled(t, env, p, primary)
	if _, err := d.summaryLoop(s); err != nil {
		t.Fatal(err)
	}
	return p, s
}

func TestAgentsListNamesThePrimaryWithoutOfferingToUntickIt(t *testing.T) {
	t.Run("several agents", func(t *testing.T) {
		p, s := changeOnce(t, summaryHome(t), adapter.Codex)

		if !strings.HasPrefix(p.titles[0], "Agents:") || !strings.Contains(p.titles[0], "\n  Codex (primary), always synced") {
			t.Errorf("agents question %q does not name the primary", p.titles[0])
		}
		if slices.ContainsFunc(p.lists["Agents"], func(o string) bool { return strings.HasPrefix(o, "Codex") }) {
			t.Errorf("the primary can be toggled: %q", p.lists["Agents"])
		}
		if !slices.Equal(s.selected, fiveAgents) {
			t.Errorf("selected %v after an unchanged agents list", s.selected)
		}
	})
	t.Run("only the primary", func(t *testing.T) {
		p, _ := changeOnce(t, singleAgentHome(t), adapter.Codex)

		if slices.Contains(p.asked, "Agents") {
			t.Errorf("an agents list with nothing to toggle was asked: %q", p.titles)
		}
	})
}

func TestChangeListNamesAgentsThatKeepTheirOwnCopy(t *testing.T) {
	env := fiveAgentHome(t)
	addFile(t, filepath.Join(env.Home, ".claude", "rules", "testing.md"), "## Testing\n\nRun the unit tests.\n")
	addFile(t, filepath.Join(env.Home, ".codex", "AGENTS.md"), "## Testing\n\nRun every test.\n")

	p, _ := changeOnce(t, env, adapter.Codex)

	at := slices.IndexFunc(p.lists["Rules"], func(o string) bool { return strings.HasPrefix(o, "Testing") })
	if at < 0 || !strings.HasSuffix(p.lists["Rules"][at], "; Claude Code keeps its own") {
		t.Errorf("rules list %q does not name the kept copy", p.lists["Rules"])
	}
}

func TestWhereItGoesSkipsLinkedCopies(t *testing.T) {
	ch := probeChoice(library.KindRule, "Testing", fiveAgents)
	ch.winner = adapter.Codex
	ch.kept = map[string]string{adapter.GeminiCLI: keptOwnFile, adapter.ClaudeCode: keptOwnFile, adapter.OpenCode: keptLinked}

	got := whereItGoes(ch, &firstRunChoices{primary: adapter.Codex})

	if want := "all agents; Claude Code and Gemini CLI keep their own"; got != want {
		t.Errorf("whereItGoes = %q, want %q", got, want)
	}
}

func TestChangeListThroughTheLinePrompterPutsWhereItGoesInParens(t *testing.T) {
	both := []string{adapter.ClaudeCode, adapter.Codex}
	long := probeChoice(library.KindRule, "a rule name far longer than the list allows", both)
	items := []*choice{long, probeChoice(library.KindRule, "short\tname", both)}
	var out strings.Builder
	d := summaryDoctor(fiveAgentHome(t), LinePrompter(strings.NewReader("\n"), &out, true, false), Options{})
	s := &firstRunState{choices: &firstRunChoices{primary: adapter.Codex, tools: both, items: items}}

	if err := d.changeList(s, "Rules", items); err != nil {
		t.Fatal(err)
	}

	want := "Rules: Space to tick, Enter when done\n" +
		"  1) a rule name far longer … (all agents)\n" +
		"  2) short name (all agents)\n" +
		"choose, separated by commas [1,2]: "
	if out.String() != want {
		t.Errorf("change list:\n%q\nwant:\n%q", out.String(), want)
	}
}
