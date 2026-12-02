package doctor

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
)

func gridChoice(kind library.Kind, name string, group Group, has, reach []string) *choice {
	ch := probeChoice(kind, name, reach)
	ch.group = group
	ch.holdAll(has)
	return ch
}

func gridChoices() *firstRunChoices {
	claude, codex, gemini := adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI
	all := []string{claude, codex, gemini}
	deny := gridChoice(library.KindPermission, "rm", GroupShared, []string{claude}, []string{claude, gemini})
	deny.partly = []string{gemini}
	deny.unsupported = []string{codex}
	return &firstRunChoices{primary: codex, tools: all, items: []*choice{
		gridChoice(library.KindMCP, "docs", GroupKept, []string{claude}, []string{claude}),
		deny,
		gridChoice(library.KindRule, "Claude only", GroupShared, []string{claude}, all),
		gridChoice(library.KindRule, "Codex only", GroupShared, []string{codex}, all),
	}}
}

func TestAgentGridCountsHasGainsPartlyCannot(t *testing.T) {
	want := AgentGrid{
		Agents: []string{"Codex", "Claude Code", "Gemini CLI"},
		Kinds: []GridRow{
			{Label: "Rules", Cells: []GridCell{{Has: 1, Gains: 1}, {Has: 1, Gains: 1}, {Gains: 2}}},
			{Label: "Denies", Cells: []GridCell{{Cannot: 1}, {Has: 1}, {Partly: 1}}},
			{Label: "MCP servers", Kept: true, Cells: []GridCell{{}, {Has: 1}, {}}},
		},
	}

	if got := summaryView(gridChoices()).Grid; !reflect.DeepEqual(got, want) {
		t.Errorf("grid\n%+v\nwant\n%+v", got, want)
	}
}

func TestAgentGridRowIsKeptOnlyWhenEveryItemIsKept(t *testing.T) {
	c := gridChoices()
	c.items = append(c.items, gridChoice(library.KindRule, "unticked", GroupKept, []string{adapter.ClaudeCode}, []string{adapter.ClaudeCode}))

	rules := summaryView(c).Grid.Kinds[0]

	if rules.Label != "Rules" || rules.Kept || rules.Cells[1] != (GridCell{Has: 2, Gains: 1}) {
		t.Errorf("row %+v", rules)
	}
}

func TestAgentGridHasOnlySelectedAgents(t *testing.T) {
	c := &firstRunChoices{primary: adapter.Codex, tools: []string{adapter.Codex, adapter.GeminiCLI}, items: []*choice{
		gridChoice(library.KindHook, "format", GroupKept, []string{adapter.ClaudeCode}, []string{adapter.ClaudeCode}),
	}}

	v := summaryView(c)

	if len(v.Grid.Kinds) != 0 || v.Lead != "" || v.Gains != nil {
		t.Errorf("a row with no cell for any column: %+v", v)
	}
}

func TestAgentGridOneAgentIsEmpty(t *testing.T) {
	c := gridChoices()
	c.primary, c.tools = adapter.ClaudeCode, []string{adapter.ClaudeCode}

	v := summaryView(c)

	if !reflect.DeepEqual(v.Grid, AgentGrid{}) || v.Lead != "" || v.Gains != nil {
		t.Errorf("one agent got a flow: %+v", v)
	}
	if v.Only != "Only Claude Code was found, so nothing is shared yet." {
		t.Errorf("only %q", v.Only)
	}
	if len(v.Rows) == 0 || v.Rows[0].Group != GroupKept {
		t.Errorf("rows %+v", v.Rows)
	}
}

func TestGainsLinesSayWhatEachAgentGets(t *testing.T) {
	v := summaryView(gridChoices())

	if want := "Every agent gets everything shared. Where two disagree, Codex's version is used."; v.Lead != want {
		t.Errorf("lead %q, want %q", v.Lead, want)
	}
	want := []string{
		"Codex        gains 1 rule; cannot take 1 deny",
		"Claude Code  gains 1 rule",
		"Gemini CLI   gains 2 rules, 1 deny; takes 1 deny only partly",
	}
	if !slices.Equal(v.Gains, want) {
		t.Errorf("gains %q, want %q", v.Gains, want)
	}
}

func TestGainsLinesSayWhenAnAgentGainsNothing(t *testing.T) {
	both := []string{adapter.ClaudeCode, adapter.Codex}
	c := &firstRunChoices{primary: adapter.ClaudeCode, tools: both, items: []*choice{
		gridChoice(library.KindRule, "Claude only", GroupShared, []string{adapter.ClaudeCode}, both),
	}}
	want := []string{"Claude Code  gains nothing", "Codex        gains 1 rule"}

	if got := summaryView(c).Gains; !slices.Equal(got, want) {
		t.Errorf("gains %q, want %q", got, want)
	}
}

func TestAgentGridCountsAKeptOwnVersionAsHad(t *testing.T) {
	claude, codex := adapter.ClaudeCode, adapter.Codex
	shared := gridChoice(library.KindMCP, "docs", GroupShared, []string{claude}, []string{claude, codex})
	shared.unsupported = []string{adapter.GeminiCLI}
	shared.kept = map[string]string{codex: keptOwnFile, adapter.GeminiCLI: keptOwnFile}
	c := &firstRunChoices{primary: claude, tools: []string{claude, codex, adapter.GeminiCLI}, items: []*choice{shared}}
	want := []GridCell{{Has: 1}, {Has: 1}, {Has: 1}}

	if got := agentGrid(c).Kinds[0].Cells; !slices.Equal(got, want) {
		t.Errorf("cells %+v, want %+v", got, want)
	}
	for _, line := range gainsLines(c) {
		if !strings.HasSuffix(line, "  gains nothing") {
			t.Errorf("line %q", line)
		}
	}
}

func TestAgentGridCountsASiblingVersionOnce(t *testing.T) {
	p := &summaryPrompter{
		replies: []string{"Change what is shared", "Apply"},
		ticks:   map[string][]string{"MCP servers": {"docs"}},
	}
	d, s := settled(t, summaryHome(t), p, adapter.Codex)
	servers := func() GridCell {
		for _, row := range agentGrid(s.choices).Kinds {
			if row.Label == "MCP servers" {
				return row.Cells[0]
			}
		}
		return GridCell{}
	}
	before := servers()

	if _, err := d.summaryLoop(s); err != nil {
		t.Fatal(err)
	}

	if after := servers(); before.Has == 0 || after != (GridCell{Has: before.Has}) {
		t.Errorf("Codex MCP cell %+v after sharing one docs version, had %d", after, before.Has)
	}
	if codex := gainsLines(s.choices)[0]; !strings.HasPrefix(codex, "Codex ") || strings.Contains(codex, "MCP server") {
		t.Errorf("gains line %q", codex)
	}
}

func TestAgentGridCountsWhatAnUntickedDifferenceLeavesBehind(t *testing.T) {
	both := []string{adapter.ClaudeCode, adapter.Codex}
	different := gridChoice(library.KindRule, "Testing", GroupDifferent, both, both)
	different.winner = adapter.ClaudeCode
	different.setShared(false)
	different.kept = different.cand.originals
	c := &firstRunChoices{primary: adapter.ClaudeCode, tools: both, items: []*choice{different}}
	want := []GridCell{{Has: 1}, {Has: 1}}

	if got := agentGrid(c).Kinds[0].Cells; !slices.Equal(got, want) {
		t.Errorf("cells %+v, want %+v", got, want)
	}
}

func TestAgentGridCountsALinkedCopyAsHad(t *testing.T) {
	claude, codex := adapter.ClaudeCode, adapter.Codex
	for _, group := range []Group{GroupShared, GroupKept} {
		ch := gridChoice(library.KindSkill, "linked", group, []string{claude}, []string{claude, codex})
		ch.kept = map[string]string{codex: keptLinked}
		c := &firstRunChoices{primary: claude, tools: []string{claude, codex}, items: []*choice{ch}}

		if got := agentGrid(c).Kinds[0].Cells[1]; got != (GridCell{Has: 1}) {
			t.Errorf("group %v: cell %+v", group, got)
		}
	}
}

func TestLeadNamesTheVersionThatIsUsed(t *testing.T) {
	claude, codex, gemini := adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI
	type won struct {
		by       string
		reviewed bool
	}
	for _, tc := range []struct {
		name string
		won  []won
		want string
	}{
		{"no differences", nil, "Codex's version"},
		{"the primary wins", []won{{by: codex}}, "Codex's version"},
		{"one other agent wins what the primary lacks", []won{{by: claude}, {by: claude}}, "Claude Code's version"},
		{"the primary wins some and lacks others", []won{{by: codex}, {by: claude}}, "Codex's version where it has one"},
		{"two other agents win", []won{{by: claude}, {by: gemini}}, "Codex's version where it has one"},
		{"another agent chosen in review", []won{{by: claude, reviewed: true}}, "the version you chose"},
		{"the primary chosen in review", []won{{by: codex, reviewed: true}}, "the version you chose"},
		{"review and default mixed", []won{{by: codex}, {by: claude, reviewed: true}}, "the version you chose"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := gridChoices()
			for at, w := range tc.won {
				different := gridChoice(library.KindRule, fmt.Sprint("Testing ", at), GroupDifferent, c.tools, c.tools)
				different.winner, different.reviewed = w.by, w.reviewed
				c.items = append(c.items, different)
			}
			want := "Every agent gets everything shared. Where two disagree, " + tc.want + " is used."

			if got := summaryView(c).Lead; got != want {
				t.Errorf("lead %q, want %q", got, want)
			}
		})
	}
}

func TestOverrideRecordsAReviewedWinner(t *testing.T) {
	_, s := settled(t, summaryHome(t), &summaryPrompter{}, adapter.Codex)
	different := findChoice(t, s.choices, library.KindRule, "Testing")
	if different.reviewed || !strings.Contains(summaryView(s.choices).Lead, "Codex's version is used.") {
		t.Fatalf("before review: reviewed %v, lead %q", different.reviewed, summaryView(s.choices).Lead)
	}
	s.winners = map[string]string{different.key: adapter.ClaudeCode}

	if err := s.settleWith(summaryDoctor(summaryHome(t), &summaryPrompter{}, Options{})); err != nil {
		t.Fatal(err)
	}

	if got := findChoice(t, s.choices, library.KindRule, "Testing"); !got.reviewed || got.winner != adapter.ClaudeCode {
		t.Errorf("reviewed %v winner %s", got.reviewed, got.winner)
	}
	if lead := summaryView(s.choices).Lead; !strings.Contains(lead, "the version you chose is used.") {
		t.Errorf("lead %q", lead)
	}
}

func TestSummarySaysWhenEveryAgentAlreadyHasEverything(t *testing.T) {
	both := []string{adapter.ClaudeCode, adapter.Codex}
	c := &firstRunChoices{primary: adapter.ClaudeCode, tools: both, items: []*choice{
		gridChoice(library.KindRule, "Both", GroupShared, both, both),
		gridChoice(library.KindHook, "format", GroupKept, []string{adapter.ClaudeCode}, []string{adapter.ClaudeCode}),
	}}

	v := summaryView(c)

	if want := []string{"Every agent already has everything shared."}; v.Lead == "" || !slices.Equal(v.Gains, want) {
		t.Errorf("lead %q, gains %q", v.Lead, v.Gains)
	}
	want := summaryTitle + `

  Every agent gets everything shared. Where two disagree, Claude Code's version
    is used.

  Every agent already has everything shared.

  Keep with their agent      1 hook
`
	if got := renderSummary(c); !strings.HasPrefix(got, want) {
		t.Errorf("summary:\n%s", got)
	}
}

func TestNoFlowWhenNothingIsShared(t *testing.T) {
	both := []string{adapter.ClaudeCode, adapter.Codex}
	c := &firstRunChoices{primary: adapter.ClaudeCode, tools: both, items: []*choice{
		gridChoice(library.KindHook, "format", GroupKept, []string{adapter.ClaudeCode}, []string{adapter.ClaudeCode}),
	}}

	if v := summaryView(c); v.Lead != "" || v.Gains != nil {
		t.Errorf("lead %q, gains %q", v.Lead, v.Gains)
	}
}

func TestDifferencesRowIsWordedLikeTheLead(t *testing.T) {
	claude, gemini := adapter.ClaudeCode, adapter.GeminiCLI
	for _, tc := range []struct {
		name     string
		reviewed bool
		want     string
	}{
		{"two default winners", false, "2 items, Codex's version where it has one replaces the others"},
		{"one of them reviewed", true, "2 items, the chosen version replaces the others"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := gridChoices()
			for at, winner := range []string{claude, gemini} {
				different := gridChoice(library.KindRule, fmt.Sprint("Testing ", at), GroupDifferent, c.tools, c.tools)
				different.winner, different.reviewed = winner, tc.reviewed && at == 0
				c.items = append(c.items, different)
			}

			rows := summaryView(c).Rows

			if want := []SummaryRow{{Group: GroupDifferent, Value: tc.want}}; !slices.Equal(rows, want) {
				t.Errorf("rows %+v, want %+v", rows, want)
			}
		})
	}
}

func TestGainsLinesShowWhatAnAgentCannotTake(t *testing.T) {
	both := []string{adapter.ClaudeCode, adapter.Codex}
	refused := gridChoice(library.KindRule, "Claude only", GroupShared, []string{adapter.ClaudeCode}, []string{adapter.ClaudeCode})
	refused.unsupported = []string{adapter.Codex}
	c := &firstRunChoices{primary: adapter.ClaudeCode, tools: both, items: []*choice{
		gridChoice(library.KindHook, "format", GroupKept, []string{adapter.ClaudeCode}, []string{adapter.ClaudeCode}),
		refused,
	}}

	v := summaryView(c)

	want := []string{"Claude Code  gains nothing", "Codex        gains nothing; cannot take 1 rule"}
	if v.Lead == "" || !slices.Equal(v.Gains, want) || len(v.Grid.Kinds) != 2 {
		t.Errorf("view %+v", v)
	}
	summary := renderSummary(c)
	if !strings.Contains(summary, "\n  "+want[0]+"\n  "+want[1]+"\n") || strings.Contains(summary, alreadyShared) {
		t.Errorf("summary:\n%s", summary)
	}
	if !strings.Contains(summary, "\n  "+groupLabels[GroupKept]+"      1 hook\n") || len(v.Rows) != 0 {
		t.Errorf("rows %+v, summary:\n%s", v.Rows, summary)
	}
}

func TestAgentGridOrdersUnknownKindsByName(t *testing.T) {
	both := []string{adapter.ClaudeCode, adapter.Codex}
	c := &firstRunChoices{primary: adapter.ClaudeCode, tools: both}
	for _, kind := range []library.Kind{"zeta", "beta", "alpha", "gamma"} {
		c.items = append(c.items, gridChoice(kind, "x", GroupShared, both, both))
	}
	want := []string{"Alphas", "Betas", "Gammas", "Zetas"}

	for range 50 {
		var got []string
		for _, row := range agentGrid(c).Kinds {
			got = append(got, row.Label)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("rows %q, want %q", got, want)
		}
	}
}

func TestSummaryViewCarriesTheKeptCountsBesideTheGrid(t *testing.T) {
	v := summaryView(gridChoices())

	if v.Kept != "1 MCP server" {
		t.Errorf("kept %q", v.Kept)
	}

	shared := gridChoices()
	shared.items = shared.items[1:]
	if got := summaryView(shared).Kept; got != "" {
		t.Errorf("kept %q with nothing kept", got)
	}

	alone := gridChoices()
	alone.primary, alone.tools = adapter.ClaudeCode, []string{adapter.ClaudeCode}
	if got := summaryView(alone).Kept; got != "" {
		t.Errorf("kept %q without a grid, where the rows already say it", got)
	}
}

func TestPlainSummaryLeadsWithTheFlow(t *testing.T) {
	c := gridChoices()
	different := gridChoice(library.KindRule, "Testing", GroupDifferent, c.tools, c.tools)
	different.winner = adapter.Codex
	c.items = append(c.items, different)
	c.leftAlone = 2

	v := summaryView(c)
	want := summaryTitle + `

  Every agent gets everything shared. Where two disagree, Codex's version is
    used.

  Codex        gains 1 rule; cannot take 1 deny
  Claude Code  gains 1 rule
  Gemini CLI   gains 2 rules, 1 deny; takes 1 deny only partly

  Keep with their agent      1 MCP server
  Different between agents   1 item, Codex's version replaces the others
  Left alone                 2 items in files managed elsewhere (symlinks)
`

	if got := renderSummary(c); !strings.HasPrefix(got, want) {
		t.Errorf("summary:\n%s\nwant it to start:\n%s", got, want)
	}
	groups := []Group{}
	for _, row := range v.Rows {
		groups = append(groups, row.Group)
	}
	if !slices.Equal(groups, []Group{GroupDifferent, GroupLeftAlone}) {
		t.Errorf("view rows %+v, want only differences and left alone beside the grid", v.Rows)
	}
}
