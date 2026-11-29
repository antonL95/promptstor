package doctor

import (
	"bytes"
	"fmt"
	"os"

	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/preview"
)

const questionApply = "Apply these changes?"

var applyOptions = []string{"yes", "no", "preview"}

func (d *doctor) printPreview(s *firstRunState, p engine.Plan) error {
	d.w.printf("\nPreview of the first sync:\n")
	for _, m := range s.moves {
		if m.after != nil {
			d.w.printf("move rules into the managed section:\n%s", preview.UnifiedDiff(m.path, m.before, m.after))
		}
	}
	if d.w.err != nil {
		return d.w.done()
	}
	if _, err := preview.Plan(d.w.w, p, preview.Options{Diffs: true}); err != nil {
		return err
	}
	d.printNotes(p)
	return nil
}

func (d *doctor) confirmApply(s *firstRunState, p engine.Plan) (bool, error) {
	def := 1
	if d.opt.Yes {
		def = 0
	}
	for {
		at, err := d.p.Select(questionApply, applyOptions, def)
		if err != nil {
			return false, err
		}
		if applyOptions[at] != "preview" {
			return applyOptions[at] == "yes", nil
		}
		if err := d.printPreview(s, p); err != nil {
			return false, err
		}
	}
}

func (d *doctor) applyFiles(s *firstRunState) error {
	for _, m := range s.moves {
		if m.after == nil {
			continue
		}
		current, err := os.ReadFile(m.path)
		if err != nil {
			return fmt.Errorf("read %s: %w", m.path, err)
		}
		if !bytes.Equal(current, m.before) {
			return fmt.Errorf("%s changed since the preview; run promptstor doctor again", m.path)
		}
		if err := fsx.WriteAtomic(m.root, m.path, m.after, m.mode); err != nil {
			return err
		}
		d.w.printf("moved rules out of %s\n", m.path)
	}
	return nil
}
