package doctor_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/testenv"
)

type progressRun struct {
	title       string
	cancellable bool
}

type presenting struct {
	*script
	t       *testing.T
	out     *bytes.Buffer
	calls   []string
	intro   []string
	runs    []progressRun
	cancels string
}

func present(t *testing.T) *presenting {
	t.Helper()
	return &presenting{script: &script{answers: []answer{{applyChanges, "Apply"}}}, t: t, out: &bytes.Buffer{}}
}

func (p *presenting) Intro(agents []string) {
	p.calls = append(p.calls, "intro")
	p.intro = slices.Clone(agents)
}

func (p *presenting) Progress(title string, cancellable bool, run func() error) error {
	p.calls = append(p.calls, "start "+title)
	p.runs = append(p.runs, progressRun{title, cancellable})
	if title == p.cancels {
		return doctor.ErrCancelled
	}
	before := p.out.Len()
	err := run()
	if p.out.Len() != before {
		p.t.Errorf("%q printed while its spinner ran:\n%s", title, p.out.String()[before:])
	}
	p.calls = append(p.calls, "end "+title)
	return err
}

func (p *presenting) Summary(_ doctor.SummaryView, actions []string, def int) (int, error) {
	p.calls = append(p.calls, "summary")
	at := slices.Index(actions, "Apply")
	if at < 0 {
		p.t.Errorf("actions %q lack Apply, default %d", actions, def)
	}
	return max(at, 0), nil
}

func (p *presenting) Review([]doctor.DiffView) ([]int, error) {
	p.t.Error("Review was called")
	return nil, errors.New("not drawn yet")
}

func (p *presenting) Result(doctor.ResultView) { p.calls = append(p.calls, "result") }

func TestFirstRunUsesPresenterSpinners(t *testing.T) {
	env := fixtureHome(t)
	p := present(t)

	if _, err := doctor.Run(newEngine(t, env), p, p.out, doctor.Options{}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, p.out.String())
	}

	if want := []string{"Claude Code", "Codex", "Gemini CLI"}; !slices.Equal(p.intro, want) {
		t.Errorf("Intro got %v, want %v", p.intro, want)
	}
	wantRuns := []progressRun{
		{"Looking for coding agents", true},
		{"Reading 3 agents' setup", true},
		{"Backing up and writing 3 agents", false},
	}
	if !slices.Equal(p.runs, wantRuns) {
		t.Errorf("progress runs %v, want %v", p.runs, wantRuns)
	}
	wantCalls := []string{
		"start Looking for coding agents", "end Looking for coding agents",
		"intro",
		"start Reading 3 agents' setup", "end Reading 3 agents' setup",
		"summary",
		"start Backing up and writing 3 agents", "end Backing up and writing 3 agents",
		"result",
	}
	if !slices.Equal(p.calls, wantCalls) {
		t.Errorf("calls %q, want %q", p.calls, wantCalls)
	}
	if out := p.out.String(); strings.Contains(out, "Done. ") || strings.Contains(out, "PromptStor found") {
		t.Errorf("want no plain result and no found line:\n%s", out)
	}
}

func TestDetailsFirstRunDoesNotUseThePresenter(t *testing.T) {
	env := fixtureHome(t)
	p := present(t)

	if _, err := doctor.Run(newEngine(t, env), p, p.out, doctor.Options{Details: true}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, p.out.String())
	}

	if len(p.calls) > 0 {
		t.Errorf("--details used the presenter: %q", p.calls)
	}
	if out := p.out.String(); !strings.Contains(out, "PromptStor found 3 coding agents") {
		t.Errorf("--details lacks the found line:\n%s", out)
	}
}

func TestCancellingASpinnerWritesNothing(t *testing.T) {
	for _, title := range []string{"Looking for coding agents", "Reading 3 agents' setup"} {
		t.Run(title, func(t *testing.T) {
			env := fixtureHome(t)
			before := testenv.TreeHash(t, env.Home)
			p := present(t)
			p.cancels = title

			_, err := doctor.Run(newEngine(t, env), p, p.out, doctor.Options{})

			if !errors.Is(err, doctor.ErrCancelled) {
				t.Fatalf("err = %v; want ErrCancelled", err)
			}
			if testenv.TreeHash(t, env.Home) != before {
				t.Error("the home changed")
			}
			if p.out.Len() > 0 {
				t.Errorf("printed after the cancel:\n%s", p.out.String())
			}
		})
	}
}
