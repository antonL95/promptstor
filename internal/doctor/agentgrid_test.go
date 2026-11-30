package doctor

import (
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
	had := func() int {
		for _, row := range agentGrid(s.choices).Kinds {
			if row.Label == "MCP servers" {
				return row.Cells[0].Has
			}
		}
		return 0
	}
	before := had()

	if _, err := d.summaryLoop(s); err != nil {
		t.Fatal(err)
	}

	if after := had(); before == 0 || after != before {
		t.Errorf("Codex has %d MCP servers after sharing one docs version, had %d", after, before)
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

	different.kept = map[string]string{adapter.Codex: keptLinked}
	if got := agentGrid(c).Kinds[0].Cells[1]; got != (GridCell{}) {
		t.Errorf("a linked copy is counted: %+v", got)
	}
}

func TestLeadNamesTheVersionThatIsUsed(t *testing.T) {
	for _, tc := range []struct {
		name    string
		winners []string
		want    string
	}{
		{"no differences", nil, "Codex's version"},
		{"the primary wins", []string{adapter.Codex}, "Codex's version"},
		{"another agent wins", []string{adapter.ClaudeCode}, "the version you chose"},
		{"mixed winners", []string{adapter.Codex, adapter.ClaudeCode}, "the version you chose"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := gridChoices()
			for _, winner := range tc.winners {
				different := gridChoice(library.KindRule, "Testing "+winner, GroupDifferent, c.tools, c.tools)
				different.winner = winner
				c.items = append(c.items, different)
			}
			want := "Every agent gets everything shared. Where two disagree, " + tc.want + " is used."

			if got := summaryView(c).Lead; got != want {
				t.Errorf("lead %q, want %q", got, want)
			}
		})
	}
}

func TestNoFlowWhenNoAgentGainsAnything(t *testing.T) {
	both := []string{adapter.ClaudeCode, adapter.Codex}
	refused := gridChoice(library.KindRule, "Claude only", GroupShared, []string{adapter.ClaudeCode}, []string{adapter.ClaudeCode})
	refused.unsupported = []string{adapter.Codex}
	c := &firstRunChoices{primary: adapter.ClaudeCode, tools: both, items: []*choice{
		gridChoice(library.KindHook, "format", GroupKept, []string{adapter.ClaudeCode}, []string{adapter.ClaudeCode}),
		refused,
	}}

	v := summaryView(c)

	if v.Lead != "" || v.Gains != nil || len(v.Grid.Kinds) != 2 {
		t.Errorf("view %+v", v)
	}
	summary := renderSummary(c)
	if strings.Contains(summary, "gains") || strings.Contains(summary, "Every agent") {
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
