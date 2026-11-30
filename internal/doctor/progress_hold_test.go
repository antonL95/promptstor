package doctor

import (
	"bytes"
	"errors"
	"testing"
)

type inlinePresenter struct {
	Prompter
	during func()
}

func (p inlinePresenter) Intro([]string) {}

func (p inlinePresenter) Summary(SummaryView, []string, int) (int, error) { return 0, errAsked }

func (p inlinePresenter) Review([]DiffView) ([]int, error) { return nil, errAsked }

func (p inlinePresenter) Result(ResultView) {}

func (p inlinePresenter) Drift(DriftView, []string, int) (int, error) { return 0, errAsked }

func (p inlinePresenter) Decide(DecisionView, []string, int) (int, error) { return 0, errAsked }

func (p inlinePresenter) Ready(SyncView, []string, int) (int, error) { return 0, errAsked }

func (p inlinePresenter) Synced(SyncedView) {}

func (p inlinePresenter) Progress(_ string, _ bool, run func() error) error {
	err := run()
	p.during()
	return err
}

func TestProgressHoldsBackWhatItsRunPrints(t *testing.T) {
	var out bytes.Buffer
	var warned []string
	var whileRunning string
	var warnedWhileRunning int
	d := &doctor{w: &writer{w: &out}}
	d.e.Warn = func(err error) { warned = append(warned, err.Error()) }
	d.p = inlinePresenter{during: func() { whileRunning, warnedWhileRunning = out.String(), len(warned) }}
	failed := errors.New("the write failed")

	err := d.progress("Writing", false, func() error {
		d.w.printf("not pulled: %s\n", "a duplicate")
		e, err := d.engineFor(d.e.Config)
		if err != nil {
			return err
		}
		e.Warn(errors.New("old snapshots stay"))
		return failed
	})

	if !errors.Is(err, failed) {
		t.Fatalf("err = %v; want %v", err, failed)
	}
	if whileRunning != "" || warnedWhileRunning != 0 {
		t.Errorf("printed %q and warned %d times while the spinner ran", whileRunning, warnedWhileRunning)
	}
	if got, want := out.String(), "not pulled: a duplicate\n"; got != want {
		t.Errorf("printed %q after the spinner, want %q", got, want)
	}
	if len(warned) != 1 || warned[0] != "old snapshots stay" {
		t.Errorf("warnings %q", warned)
	}
	d.w.printf("later\n")
	if got, want := out.String(), "not pulled: a duplicate\nlater\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
}
