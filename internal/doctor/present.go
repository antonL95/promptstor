package doctor

import (
	"fmt"
	"strings"
)

const (
	titleLooking = "Looking for coding agents"
	titleReading = "Reading %s setup"
	titleWriting = "Backing up and writing %s"
)

type Presenter interface {
	Intro(agents []string)
	Progress(title string, cancellable bool, run func() error) error
	Summary(v SummaryView, actions []string, def int) (int, error)
	Review(diffs []DiffView) ([]int, error)
	Result(v ResultView)
	Drift(v DriftView, actions []string, def int) (int, error)
	Decide(v DecisionView, options []string, def int) (int, error)
	Ready(v SyncView, actions []string, def int) (int, error)
	Synced(v SyncedView)
}

func (d *doctor) presenter() (Presenter, bool) {
	if d.opt.Details {
		return nil, false
	}
	p, found := d.p.(Presenter)
	return p, found
}

func (d *doctor) progress(title string, cancellable bool, run func() error) error {
	p, found := d.presenter()
	if !found {
		return run()
	}
	defer d.holdOutput()()
	return p.Progress(title, cancellable, run)
}

func (d *doctor) holdOutput() (release func()) {
	shown := d.w
	var printed strings.Builder
	var warnings []func()
	d.w, d.heldWarnings = &writer{w: &printed}, &warnings
	return func() {
		d.w, d.heldWarnings = shown, nil
		d.w.printf("%s", printed.String())
		for _, warn := range warnings {
			warn()
		}
	}
}

func possessiveAgents(n int) string {
	if n == 1 {
		return "1 agent's"
	}
	return fmt.Sprintf("%d agents'", n)
}
