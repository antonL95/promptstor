package doctor

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/testenv"
)

func TestSummaryViewMatchesRenderSummary(t *testing.T) {
	fixtures := map[string]func(t *testing.T) *firstRunChoices{
		"differences":  settledChoices(summaryHome, adapter.Codex),
		"one agent":    settledChoices(singleAgentHome, adapter.Codex),
		"partly deny":  settledChoices(partlyDenyHome, adapter.ClaudeCode),
		"five agents":  settledChoices(fiveAgentHome, adapter.ClaudeCode),
		"capped notes": func(*testing.T) *firstRunChoices { return crowdedChoices() },
	}
	for name, choices := range fixtures {
		t.Run(name, func(t *testing.T) {
			c := choices(t)
			summary, v := renderSummary(c), summaryView(c)

			if !strings.HasPrefix(summary, v.Title+":\n") || strings.HasSuffix(v.Title, ":") {
				t.Errorf("title %q:\n%s", v.Title, summary)
			}
			printed := 0
			for _, label := range groupLabels {
				printed += strings.Count(summary, "\n  "+label+" ")
			}
			kept := countSummary(c).kept
			unlisted := 0
			if len(v.Grid.Kinds) > 0 && kept.total() > 0 {
				unlisted = 1
				if !strings.Contains(summary, "\n  "+groupLabels[GroupKept]+" ") {
					t.Errorf("the kept row is not printed:\n%s", summary)
				}
			}
			if len(v.Rows)+unlisted != printed {
				t.Errorf("%d rows, %d printed:\n%s", len(v.Rows), printed, summary)
			}
			if (v.Lead != "") != (len(c.tools) > 1) || len(v.Gains) != len(v.Grid.Agents) {
				t.Errorf("lead %q, %d gains lines for %q", v.Lead, len(v.Gains), v.Grid.Agents)
			}
			unwrapped := strings.ReplaceAll(summary, "\n    ", " ")
			for _, line := range slices.Concat([]string{v.Lead}, v.Gains) {
				if line != "" && !strings.Contains(unwrapped, "\n  "+line+"\n") {
					t.Errorf("flow line %q is not printed:\n%s", line, summary)
				}
			}
			at := 0
			for _, row := range v.Rows {
				next := strings.Index(summary[at:], "  "+groupLabels[row.Group])
				line, _, _ := strings.Cut(summary[at+max(next, 0):], "\n")
				if next < 0 || !strings.HasSuffix(line, " "+row.Value) {
					t.Errorf("row %v %q is not printed in order:\n%s", row.Group, row.Value, summary)
				}
				at += max(next, 0)
			}
			if (v.Only != "") != (len(c.tools) == 1) || !strings.Contains(summary, v.Only) {
				t.Errorf("only %q:\n%s", v.Only, summary)
			}
			notes, _ := summaryNotes(c)
			if !slices.Equal(v.Notes, notes) {
				t.Errorf("notes %q, want %q", v.Notes, notes)
			}
			for _, note := range v.Notes {
				if !strings.Contains(summary, "\n  "+note+"\n") {
					t.Errorf("note %q is not printed:\n%s", note, summary)
				}
			}
			if len(v.Also) != 2 {
				t.Fatalf("also %q, want two lines", v.Also)
			}
			for _, line := range v.Also {
				if strings.HasPrefix(line, " ") || !strings.Contains(summary, "\n  "+line+"\n") {
					t.Errorf("also line %q:\n%s", line, summary)
				}
			}
		})
	}
}

func settledChoices(home func(t *testing.T) paths.Env, primary string) func(t *testing.T) *firstRunChoices {
	return func(t *testing.T) *firstRunChoices {
		t.Helper()
		_, s := settled(t, home(t), &summaryPrompter{}, primary)
		return s.choices
	}
}

type viewing struct {
	*summaryPrompter
	views    []SummaryView
	actions  [][]string
	defaults []int
	answer   string
}

func (p *viewing) Intro([]string) {}

func (p *viewing) Progress(_ string, _ bool, run func() error) error { return run() }

func (p *viewing) Review([]DiffView) ([]int, error) { return nil, errAsked }

func (p *viewing) Result(ResultView) {}

func (p *viewing) Drift(DriftView, []string, int) (int, error) { return 0, errAsked }

func (p *viewing) Decide(DecisionView, []string, int) (int, error) { return 0, errAsked }

func (p *viewing) Ready(SyncView, []string, int) (int, error) { return 0, errAsked }

func (p *viewing) Synced(SyncedView) {}

func (p *viewing) Summary(v SummaryView, actions []string, def int) (int, error) {
	p.views = append(p.views, v)
	p.actions = append(p.actions, actions)
	p.defaults = append(p.defaults, def)
	return max(slices.Index(actions, p.answer), 0), nil
}

func TestSummaryLoopAsksThePresenter(t *testing.T) {
	p := &viewing{summaryPrompter: &summaryPrompter{}, answer: optionCancel}
	d, s := settled(t, summaryHome(t), p, adapter.Codex)

	apply, err := d.summaryLoop(s)

	if err != nil || apply {
		t.Fatalf("summary loop = %v, %v; want the chosen Cancel", apply, err)
	}
	if len(p.views) != 1 || !slices.Equal(p.views[0].Rows, summaryView(s.choices).Rows) {
		t.Errorf("views %+v", p.views)
	}
	if !slices.Equal(p.actions[0], summaryOptions(s.choices)) || p.defaults[0] != 0 {
		t.Errorf("actions %q default %d", p.actions[0], p.defaults[0])
	}
	if len(p.summaries) != 0 {
		t.Errorf("the plain summary was asked too: %q", p.summaries)
	}
}

func TestDetailsSummaryLoopSelectsThePlainSummary(t *testing.T) {
	p := &viewing{summaryPrompter: &summaryPrompter{}}
	d, s := settled(t, summaryHome(t), p, adapter.Codex)
	d.opt.Details = true

	if _, err := d.summaryLoop(s); err != nil {
		t.Fatal(err)
	}

	if len(p.views) != 0 || len(p.summaries) != 1 {
		t.Errorf("--details drew %d views and %d plain summaries", len(p.views), len(p.summaries))
	}
}

func TestDryRunShowsTheSummaryThroughThePresenter(t *testing.T) {
	for name, tc := range map[string]struct {
		opt   Options
		drawn bool
	}{
		"dry run":             {Options{DryRun: true}, true},
		"dry run and yes":     {Options{DryRun: true, Yes: true}, false},
		"dry run and details": {Options{DryRun: true, Details: true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			env := summaryHome(t)
			before := testenv.TreeHash(t, env.Home)
			p := &viewing{summaryPrompter: &summaryPrompter{}}
			_, s := settled(t, env, p, adapter.Codex)
			var out bytes.Buffer
			d := summaryDoctor(env, p, tc.opt)
			d.w = &writer{w: &out}

			if err := d.confirmSummary(s); err != nil {
				t.Fatal(err)
			}

			if drawn := len(p.views) == 1; drawn != tc.drawn {
				t.Errorf("drawn %v, want %v", drawn, tc.drawn)
			}
			if tc.drawn && (p.actions[0] != nil || out.Len() != 0) {
				t.Errorf("actions %q, printed %q", p.actions[0], out.String())
			}
			if !tc.drawn && out.String() != "\n"+renderSummary(s.choices) {
				t.Errorf("printed %q", out.String())
			}
			if testenv.TreeHash(t, env.Home) != before {
				t.Error("the home changed")
			}
		})
	}
}
