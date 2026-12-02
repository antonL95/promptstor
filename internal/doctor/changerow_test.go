package doctor

import (
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
)

const keepTicks = -1

type togglingPrompter struct {
	summaryPrompter
	toggle int
	opts   []string
}

func (p *togglingPrompter) MultiSelect(_ string, opts []string, defs []int) ([]int, error) {
	p.opts = opts
	if p.toggle == keepTicks {
		return defs, nil
	}
	if at := slices.Index(defs, p.toggle); at >= 0 {
		return slices.Delete(slices.Clone(defs), at, at+1), nil
	}
	return append(slices.Clone(defs), p.toggle), nil
}

func choicesOfKind(s *firstRunState, kind library.Kind) []*choice {
	var items []*choice
	for _, ch := range s.choices.items {
		if ch.cand.it.Kind == kind {
			items = append(items, ch)
		}
	}
	return items
}

func listAndToggle(t *testing.T, d *doctor, s *firstRunState, kind library.Kind, toggle int) []string {
	t.Helper()
	p := &togglingPrompter{toggle: toggle}
	d.p = p
	forms, err := d.asTicked(s, s.choices.items)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.changeList(s, string(kind), choicesOfKind(s, kind), forms); err != nil {
		t.Fatal(err)
	}
	if err := d.resettle(s); err != nil {
		t.Fatal(err)
	}
	return p.opts
}

func TestChangeRowSaysFromWhereToWhere(t *testing.T) {
	claude, codex, gemini := adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI
	all := []string{claude, codex, gemini}
	shared := gridChoice(library.KindRule, "shared", GroupShared, []string{claude}, all)
	allBut := gridChoice(library.KindPermission, "rm", GroupShared, []string{claude}, []string{claude, gemini})
	allBut.unsupported = []string{codex}
	keptOwn := gridChoice(library.KindRule, "own", GroupShared, []string{codex}, all)
	keptOwn.kept = map[string]string{claude: keptOwnFile}
	items := []*choice{shared, allBut, keptOwn}
	p := &togglingPrompter{toggle: keepTicks}
	d := summaryDoctor(fiveAgentHome(t), p, Options{})
	s := &firstRunState{choices: &firstRunChoices{primary: codex, tools: all, items: items}}

	if err := d.changeList(s, "Rules", items, nil); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"shared\tClaude Code → all agents\tstays in Claude Code only",
		"rm\tClaude Code → all agents but Codex\tstays in Claude Code only",
		"own\tCodex → all agents; Claude Code keeps its own\tstays in Codex and Claude Code only",
	}
	if !slices.Equal(p.opts, want) {
		t.Errorf("labels\n%q\nwant\n%q", p.opts, want)
	}
}

func TestChangeRowNeverNamesASourceAsKeepingItsOwn(t *testing.T) {
	claude, codex, gemini := adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI
	all := []string{claude, codex, gemini}
	row := func(name, winner string, holders, keepers, unsupported []string) *choice {
		ch := gridChoice(library.KindRule, name, GroupShared, holders, all)
		ch.winner, ch.unsupported, ch.kept = winner, unsupported, map[string]string{}
		for _, tool := range keepers {
			ch.kept[tool] = keptOwnFile
		}
		return ch
	}
	items := []*choice{
		row("only holder", codex, []string{codex}, []string{codex}, nil),
		row("and cannot", codex, []string{codex}, []string{codex}, []string{gemini}),
		row("winner keeps", codex, []string{codex, claude}, []string{codex}, nil),
		row("loser keeps", codex, []string{codex, claude}, []string{claude}, nil),
		row("both keep", codex, []string{codex, claude}, []string{claude, codex}, nil),
		row("all keep", codex, all, all, nil),
	}
	p := &togglingPrompter{toggle: keepTicks}
	d := summaryDoctor(fiveAgentHome(t), p, Options{})
	s := &firstRunState{choices: &firstRunChoices{primary: codex, tools: all, items: items}}

	if err := d.changeList(s, "Rules", items, nil); err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, opt := range p.opts {
		_, ticked, _ := SplitOption(opt)
		got = append(got, ticked)
	}
	want := []string{
		"Codex → all other agents",
		"Codex → all other agents but Gemini CLI",
		"Codex → all other agents",
		"Codex → all agents; Claude Code keeps its own",
		"Codex and Claude Code → all other agents",
		"Codex, Claude Code and Gemini CLI → all agents",
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows\n%q\nwant\n%q", got, want)
	}
}

func TestUntickedRowSaysWhereTickingWouldSendIt(t *testing.T) {
	for _, kind := range []library.Kind{library.KindMCP, library.KindHook, library.KindRule} {
		t.Run(string(kind), func(t *testing.T) {
			_, first := settled(t, summaryHome(t), &summaryPrompter{}, adapter.Codex)
			count := len(choicesOfKind(first, kind))
			if count == 0 {
				t.Fatal("the fixture has no such item, the check proves nothing")
			}
			for at := range count {
				d, s := settled(t, summaryHome(t), &summaryPrompter{}, adapter.Codex)
				if choicesOfKind(s, kind)[at].shared() {
					listAndToggle(t, d, s, kind, at)
				}
				if choicesOfKind(s, kind)[at].shared() {
					t.Fatalf("item %d could not be unticked", at)
				}

				predicted := listAndToggle(t, d, s, kind, at)[at]
				ticked := choicesOfKind(s, kind)[at]
				actual := listAndToggle(t, d, s, kind, keepTicks)[at]

				if !ticked.shared() {
					t.Fatalf("item %d did not become shared: %q", at, predicted)
				}
				if predicted != actual {
					t.Errorf("predicted %q, after ticking it reads %q", predicted, actual)
				}
				_, detail, unticked := SplitOption(predicted)
				if !strings.Contains(detail, " → all agents") || !strings.HasPrefix(unticked, "stays in ") {
					t.Errorf("row reads %q", predicted)
				}
				if named := strings.Contains(detail, "all agents but "); named != (len(ticked.unsupported) > 0) {
					t.Errorf("predicted %q, ticked it cannot reach %v", detail, ticked.unsupported)
				}
			}
		})
	}
}
