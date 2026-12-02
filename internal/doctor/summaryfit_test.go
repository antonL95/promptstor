package doctor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
)

const (
	fallbackRows    = 24
	crowdedFlowRows = 16
)

func probeChoice(kind library.Kind, name string, reach []string) *choice {
	it := library.Item{Kind: kind, Name: name}
	if kind == library.KindPermission {
		it.Portable = &library.PortablePermission{DenyCommands: []string{name}}
	}
	return &choice{cand: &candidate{it: it}, group: GroupShared, reach: reach, versions: map[string]library.Item{}}
}

func crowdedChoices() *firstRunChoices {
	agents := append(slices.Clone(fiveAgents), adapter.Cursor)
	c := &firstRunChoices{primary: adapter.Codex, tools: agents, leftAlone: 579, moved: 3}
	for _, tool := range agents {
		others := slices.DeleteFunc(slices.Clone(agents), func(t string) bool { return t == tool })
		unsupported := probeChoice(library.KindPermission, "deny-"+tool, others)
		unsupported.unsupported = []string{tool}
		partly := probeChoice(library.KindPermission, "partly-"+tool, agents)
		partly.partly = []string{tool}
		rule := probeChoice(library.KindRule, "unsupported rule "+tool, others)
		rule.unsupported = []string{tool}
		own := probeChoice(library.KindRule, "own copy of a long rule name for "+tool, fiveAgents)
		own.kept = map[string]string{tool: keptOwnFile}
		linked := probeChoice(library.KindSkill, "linked-"+tool, fiveAgents)
		linked.kept = map[string]string{tool: keptLinked}
		c.items = append(c.items, unsupported, partly, rule, own, linked)
	}
	different := probeChoice(library.KindRule, "Testing", fiveAgents)
	different.group = GroupDifferent
	different.winner = adapter.Codex
	different.replaces = []plan.SnapshotEntry{{Path: "/a"}, {Path: "/b"}}
	c.items = append(c.items, different)
	return c
}

func TestSummaryFitsOneTerminalPage(t *testing.T) {
	c := crowdedChoices()
	summary := renderSummary(c)

	flow := wrap(strings.Join(flowLines(summaryView(c)), "\n"), fallbackCols-1)
	rows := len(wrap(strings.TrimRight(summary, "\n"), fallbackCols-1)) - len(flow) + len(summaryOptions(c)) + 1
	if rows > fallbackRows-1 {
		t.Errorf("summary without the flow, options and hint take %d rows at %d columns, want at most %d:\n%s", rows, fallbackCols, fallbackRows-1, summary)
	}
	if len(flow) != crowdedFlowRows {
		t.Errorf("the flow takes %d rows, want %d:\n%s", len(flow), crowdedFlowRows, summary)
	}
	for _, tool := range fiveAgents {
		if n := strings.Count(summary, "\n  "+agentName(tool)+":"); n > 1 {
			t.Errorf("%s has %d note lines, want one:\n%s", tool, n, summary)
		}
	}
	if strings.Contains(summary, "linked-") {
		t.Errorf("a linked copy is listed beside Left alone:\n%s", summary)
	}
	if !regexp.MustCompile(`\n  and \d+ more, see promptstor status\n`).MatchString(summary) {
		t.Errorf("the notes are not capped:\n%s", summary)
	}
	if !strings.Contains(summary, "2 files replaced, 3 rules moved into the managed section.") {
		t.Errorf("the capped notes lost the changed files line:\n%s", summary)
	}
}

func TestNoAckForAnAgentTheCappedSummaryHid(t *testing.T) {
	env := fiveAgentHome(t)
	c := crowdedChoices()
	for _, ch := range c.items {
		ch.cand.stored = true
		ch.cand.it.ID = library.NewID()
	}
	summary := renderSummary(c)
	d := summaryDoctor(env, &summaryPrompter{}, Options{})
	s := &firstRunState{choices: c}

	if err := d.acknowledgeImported(s); err != nil {
		t.Fatal(err)
	}

	if s.importAcks == nil || len(s.importAcks.List) == 0 {
		t.Fatal("no acknowledgement recorded for the agents the summary named")
	}
	hidden := 0
	for _, tool := range c.tools {
		if !strings.Contains(summary, "\n  "+agentName(tool)+":") {
			hidden++
		}
	}
	if hidden == 0 {
		t.Fatalf("the probe hides no agent:\n%s", summary)
	}
	for _, a := range s.importAcks.List {
		if !strings.Contains(summary, "\n  "+agentName(a.Tool)+":") {
			t.Errorf("ack for %s, whose line the cap hid:\n%s", a.Tool, summary)
		}
	}
}

func TestSummaryNoteMergesAnAgentsFacts(t *testing.T) {
	env := partlyDenyHome(t)
	addFile(t, filepath.Join(env.Home, ".codex", "skills", "lint-check", "SKILL.md"), "---\nname: lint-check\ndescription: Run the linters.\n---\nRun every linter.\n")

	_, s := settled(t, env, &summaryPrompter{}, adapter.ClaudeCode)

	if summary := renderSummary(s.choices); !strings.Contains(strings.ReplaceAll(summary, "\n    ", " "), "  Codex: cannot enforce 1 deny, enforces 1 deny only partly, keeps its own lint-check.\n") {
		t.Errorf("summary:\n%s", summary)
	}
}

func TestChangeSharesOnlyOneVersionOfAName(t *testing.T) {
	env := summaryHome(t)
	p := &summaryPrompter{
		replies: []string{"Change what is shared", "Apply"},
		ticks:   map[string][]string{"MCP servers": {"docs"}},
	}
	d, s := settled(t, env, p, adapter.Codex)

	if _, err := d.summaryLoop(s); err != nil {
		t.Fatal(err)
	}

	var shared, kept []*choice
	for _, ch := range s.choices.items {
		if ch.cand.it.Kind != library.KindMCP || ch.cand.it.Name != "docs" {
			continue
		}
		if ch.shared() {
			shared = append(shared, ch)
		} else {
			kept = append(kept, ch)
		}
	}
	if len(shared) != 1 || len(kept) != 1 {
		t.Fatalf("docs versions shared %d kept %d, want one of each", len(shared), len(kept))
	}
	if !slices.Equal(kept[0].cand.it.Targets.Include, kept[0].reach) || len(kept[0].reach) != 1 {
		t.Errorf("the other docs version targets %v, want only its own agent", kept[0].cand.it.Targets.Include)
	}
	for _, tool := range kept[0].reach {
		if !slices.Contains(shared[0].cand.it.Targets.Exclude, tool) {
			t.Errorf("the shared docs reaches %s, which keeps its own version: excludes %v", tool, shared[0].cand.it.Targets.Exclude)
		}
	}
}

func TestDecideNeverSharesTwoVersionsOfAName(t *testing.T) {
	env := summaryHome(t)
	_, s := settled(t, env, &summaryPrompter{}, adapter.Codex)
	s.share = map[string]bool{}
	for _, ch := range s.choices.items {
		if ch.cand.it.Kind == library.KindMCP && ch.cand.it.Name == "docs" {
			s.share[ch.key] = true
		}
	}

	if err := s.settleWith(summaryDoctor(env, &summaryPrompter{}, Options{})); err != nil {
		t.Fatal(err)
	}

	shared := 0
	for _, ch := range s.choices.items {
		if ch.cand.it.Kind == library.KindMCP && ch.cand.it.Name == "docs" && ch.shared() {
			shared++
		}
	}
	if shared != 1 {
		t.Errorf("%d versions of docs are shared, want one", shared)
	}
}

func (s *firstRunState) settleWith(d *doctor) error { return d.settle(s) }

func TestJSONRecordsOnlyTheAcksItReports(t *testing.T) {
	env := partlyDenyHome(t)
	var out bytes.Buffer

	if _, err := Run(replaceEngine(env), LinePrompter(strings.NewReader(""), io.Discard, false, true), &out, Options{JSON: true, Yes: true, Primary: adapter.ClaudeCode}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}

	var doc struct {
		Denies []struct {
			Item         library.ID `json:"item"`
			Acknowledged []string   `json:"acknowledged"`
		} `json:"denies"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	reported, denies := map[string]bool{}, map[library.ID]bool{}
	for _, deny := range doc.Denies {
		denies[deny.Item] = true
		for _, tool := range deny.Acknowledged {
			reported[string(deny.Item)+" "+tool] = true
		}
	}
	acks, err := policy.LoadAcks(env.AcksPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(denies) == 0 {
		t.Fatalf("no shared deny reported:\n%s", out.String())
	}
	for _, a := range acks.List {
		if denies[a.ItemID] && !reported[string(a.ItemID)+" "+a.Tool] {
			t.Errorf("--json recorded %+v without reporting it", a)
		}
	}
}

func TestSummaryShowsItemsTheLibraryCannotStore(t *testing.T) {
	env := fiveAgentHome(t)
	appendFile(t, filepath.Join(env.Home, ".claude", "CLAUDE.md"), "\n## Go Style\n\nRun gofmt.\n\n## Go-Style\n\nRun goimports.\n")

	_, s := settled(t, env, &summaryPrompter{}, adapter.ClaudeCode)
	summary := renderSummary(s.choices)

	if !strings.Contains(summary, "Not pulled into the library: Go-Style (same file name as Go Style).") {
		t.Errorf("summary hides the item the library cannot store:\n%s", summary)
	}
	rules := 0
	for _, ch := range s.choices.items {
		if ch.cand.it.Kind == library.KindRule && ch.shared() {
			rules++
		}
	}
	if want := fmt.Sprintf("\n  Gemini CLI   gains %s,", counted(rules, "rule")); !strings.Contains(summary, want) || rules != 2 {
		t.Errorf("%d shared rules, summary:\n%s", rules, summary)
	}
}
