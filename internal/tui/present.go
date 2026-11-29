package tui

import (
	"errors"

	"github.com/antonL95/promptstor/internal/doctor"
)

var errNotDrawn = errors.New("not drawn yet")

func (p *Prompter) Summary(doctor.SummaryView, []string, int) (int, error) {
	return 0, errNotDrawn
}

func (p *Prompter) Review([]doctor.DiffView) ([]int, error) {
	return nil, errNotDrawn
}

func (p *Prompter) Result(doctor.ResultView) {}
