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
