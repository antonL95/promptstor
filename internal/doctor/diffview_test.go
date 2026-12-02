package doctor

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
)

type reviewing struct {
	*viewing
	diffs  []DiffView
	choose string
	err    error
}

func (p *reviewing) Review(diffs []DiffView) ([]int, error) {
	p.diffs = diffs
	if p.err != nil {
		return nil, p.err
	}
	picked := make([]int, len(diffs))
	for at, diff := range diffs {
		picked[at] = diff.Chosen
		for index, version := range diff.Versions {
			if version.Agent == p.choose {
				picked[at] = index
			}
		}
	}
	return picked, nil
}

func newReviewing() *reviewing {
	return &reviewing{viewing: &viewing{summaryPrompter: &summaryPrompter{}}}
}

func TestDiffViewFromVersionDiff(t *testing.T) {
	p := newReviewing()
	d, s := settled(t, summaryHome(t), p, adapter.Codex)

	if err := d.reviewDifferences(s); err != nil {
		t.Fatal(err)
	}

	at := slices.IndexFunc(p.diffs, func(v DiffView) bool { return v.Name == "Testing" })
	if at < 0 {
		t.Fatalf("diffs %+v lack the Testing rule", p.diffs)
	}
	diff := p.diffs[at]
	if diff.Kind != "rule" {
		t.Errorf("kind %q, want rule", diff.Kind)
	}
	var agents []string
	var primaries []bool
	for _, version := range diff.Versions {
		agents = append(agents, version.Agent)
		primaries = append(primaries, version.Primary)
	}
	if !slices.Equal(agents, []string{"Claude Code", "Codex"}) || !slices.Equal(primaries, []bool{false, true}) {
		t.Fatalf("versions %q primaries %v", agents, primaries)
	}
	if diff.Chosen != 1 {
		t.Errorf("chosen %d, want the primary at 1", diff.Chosen)
	}
	chosen := diff.Versions[diff.Chosen].Lines
	for _, want := range []DiffLine{
		{Op: ' ', Text: "Claude Code: 2 lines differ"},
		{Op: '-', Text: "Run the unit tests before pushing."},
		{Op: '+', Text: "Run every test before pushing."},
	} {
		if !slices.Contains(chosen, want) {
			t.Errorf("lines %q lack %q", chosen, want)
		}
	}
	for index, want := range []string{"Run the unit tests before pushing.", "Run every test before pushing."} {
		if own := diff.OwnLines(index); !slices.Equal(own, []string{want}) {
			t.Errorf("%s own lines %q, want %q", agents[index], own, want)
		}
	}
}

func TestOwnLinesReadTheSectionOfThatAgent(t *testing.T) {
	removed := func(text string) DiffLine { return DiffLine{Op: '-', Text: text} }
	added := func(text string) DiffLine { return DiffLine{Op: '+', Text: text} }
	header := func(agent string) DiffLine { return DiffLine{Op: ' ', Text: agent + ": 2 lines differ"} }
	v := DiffView{Versions: []DiffVersion{
		{Agent: "Claude Code", Lines: []DiffLine{header("Codex"), removed("codex line"), added("claude line"), header("Gemini CLI"), removed("gemini line")}},
		{Agent: "Codex", Lines: []DiffLine{header("Claude Code"), removed("claude line"), added("codex line")}},
		{Agent: "Gemini CLI", Lines: []DiffLine{header("Claude Code"), removed("claude line")}},
		{Agent: "opencode", Lines: []DiffLine{header("Claude Code"), added("shared file line")}},
		{Agent: "Antigravity"},
	}}

	for at, want := range [][]string{{"claude line"}, {"codex line"}, {"gemini line"}, {"shared file line"}, nil} {
		if got := v.OwnLines(at); !slices.Equal(got, want) {
			t.Errorf("%s own lines %q, want %q", v.Versions[at].Agent, got, want)
		}
	}
}

func TestPresenterReviewSwitchesTheWinner(t *testing.T) {
	p := newReviewing()
	p.choose = "Claude Code"
	d, s := settled(t, summaryHome(t), p, adapter.Codex)

	if err := d.reviewDifferences(s); err != nil {
		t.Fatal(err)
	}

	if slices.Contains(p.asked, questionReview) {
		t.Errorf("Pick was asked too: %q", p.asked)
	}
	for _, ch := range differences(s.choices) {
		if _, held := ch.versions[adapter.ClaudeCode]; held && ch.winner != adapter.ClaudeCode {
			t.Errorf("%s winner %s", ch.cand.it.Name, ch.winner)
		}
	}
}

func TestPresenterReviewCancelKeepsTheWinners(t *testing.T) {
	p := newReviewing()
	p.err = ErrCancelled
	d, s := settled(t, summaryHome(t), p, adapter.Codex)

	err := d.reviewDifferences(s)

	if !errors.Is(err, ErrCancelled) || len(s.winners) != 0 {
		t.Errorf("err = %v, winners %v", err, s.winners)
	}
}

func TestPresenterReviewCountsEveryDifferingLine(t *testing.T) {
	env := fiveAgentHome(t)
	section := func(agent string) string {
		text := "\n## Releases\n\n"
		for at := range 15 {
			text += fmt.Sprintf("%s step %d.\n", agent, at+1)
		}
		return text
	}
	appendFile(t, filepath.Join(env.Home, ".claude", "CLAUDE.md"), section("Claude"))
	appendFile(t, filepath.Join(env.Home, ".codex", "AGENTS.md"), section("Codex"))
	p := newReviewing()
	d, s := settled(t, env, p, adapter.Codex)

	if err := d.reviewDifferences(s); err != nil {
		t.Fatal(err)
	}

	at := slices.IndexFunc(p.diffs, func(v DiffView) bool { return v.Name == "Releases" })
	if at < 0 {
		t.Fatalf("diffs %+v lack the Releases rule", p.diffs)
	}
	for index, version := range p.diffs[at].Versions {
		own := p.diffs[at].OwnLines(index)
		if version.Differs != 15 || version.Lacks != 15 || len(own) >= 15 {
			t.Errorf("%s differs %d, lacks %d, %d own lines; want 15, 15 and a cut list", version.Agent, version.Differs, version.Lacks, len(own))
		}
	}
}

func numbered(op byte, agent string, n int) []string {
	lines := make([]string, n)
	for at := range lines {
		lines[at] = fmt.Sprintf("%c%s %d", op, agent, at+1)
	}
	return lines
}

func syntheticView(sections ...[]versionSection) DiffView {
	holders := []string{adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI}[:len(sections)]
	row := PickRow{Label: "General"}
	for at, tool := range holders {
		row.Options = append(row.Options, agentName(tool))
		row.Details = append(row.Details, sectionsDetail(sections[at]))
	}
	ch := &choice{cand: &candidate{it: library.Item{Kind: library.KindRule}}}
	return diffView(ch, holders, row, adapter.ClaudeCode, sections)
}

func TestDiffViewCountsASectionCutOffEntirely(t *testing.T) {
	v := syntheticView(
		[]versionSection{
			{adapter.Codex, numbered('-', "codex", 12)},
			{adapter.GeminiCLI, append(numbered('-', "gemini", 2), numbered('+', "claude", 2)...)},
		},
		[]versionSection{{adapter.ClaudeCode, numbered('+', "codex", 12)}},
		[]versionSection{{adapter.ClaudeCode, append(numbered('-', "claude", 2), numbered('+', "gemini", 2)...)}},
	)

	gemini := v.Versions[2]
	if own := v.OwnLines(2); gemini.Differs != 2 || own != nil {
		t.Errorf("Gemini CLI differs %d, own lines %q; want 2 and none shown", gemini.Differs, own)
	}
	if codex := v.Versions[1]; codex.Differs != 12 || len(v.OwnLines(1)) != reviewDiffLines-1 {
		t.Errorf("Codex differs %d, %d own lines", codex.Differs, len(v.OwnLines(1)))
	}
}

func TestDiffViewCountsWhatAVersionOnlyLacks(t *testing.T) {
	v := syntheticView(
		[]versionSection{{adapter.Codex, numbered('+', "claude", 3)}},
		[]versionSection{{adapter.ClaudeCode, numbered('-', "claude", 3)}},
	)

	if claude := v.Versions[0]; claude.Differs != 3 || claude.Lacks != 0 {
		t.Errorf("Claude Code differs %d, lacks %d; want 3 and 0", claude.Differs, claude.Lacks)
	}
	if codex := v.Versions[1]; codex.Differs != 0 || codex.Lacks != 3 || v.OwnLines(1) != nil {
		t.Errorf("Codex differs %d, lacks %d, own %q; want 0, 3 and none", codex.Differs, codex.Lacks, v.OwnLines(1))
	}
}

func TestDetailsReviewUsesPick(t *testing.T) {
	p := newReviewing()
	d, s := settled(t, summaryHome(t), p, adapter.Codex)
	d.opt.Details = true

	if err := d.reviewDifferences(s); err != nil {
		t.Fatal(err)
	}

	if p.diffs != nil || len(p.rows) == 0 {
		t.Errorf("--details drew %d diffs and %d rows", len(p.diffs), len(p.rows))
	}
}
