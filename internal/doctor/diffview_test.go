package doctor

import (
	"errors"
	"slices"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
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
