package doctor

import (
	"fmt"
	"maps"
	"slices"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

const (
	questionReady         = "Sync these files?"
	optionReadySync       = "Sync"
	optionReadyDiffs      = "Show the diffs"
	closingNeedsOKOne     = "\nNothing synced. %s still needs your OK.\n"
	closingNeedsOK        = "\nNothing synced. %s still need your OK.\n"
	closingDeclinedStands = "\nNothing synced. What you answered No to stays as it is.\n"
	noteCodexHooksLine    = "Note: " + NoteCodexHooks + "."
	noteNotChecked        = "could not check the result: %s"
)

var readyOptions = []string{optionReadySync, optionReadyDiffs, optionCancel}

func (d *doctor) readyView(source driftSource, s staged, planned engine.Plan) (SyncView, error) {
	recorded, err := manifest.Load(d.e.Env.ManifestPath())
	if err != nil {
		return SyncView{}, err
	}
	promoted, err := d.promote(s.grants)
	if err != nil {
		return SyncView{}, err
	}
	source.items = maps.Clone(source.items)
	for _, it := range itemsOf(slices.Concat(s.items, promoted)) {
		source.items[it.ID] = it
	}
	return syncView(source, planned.Changes, recorded), nil
}

func (d *doctor) confirmSync(st *reviewState, planned engine.Plan) (bool, error) {
	view, err := d.readyView(st.source, st.staged, planned)
	if err != nil || len(view.Files) == 0 {
		return err == nil, err
	}
	for {
		at, err := d.askReady(view)
		if err != nil {
			return false, err
		}
		switch readyOptions[at] {
		case optionReadySync:
			return true, nil
		case optionReadyDiffs:
			if err := d.showPreview(planned); err != nil {
				return false, err
			}
		default:
			return false, nil
		}
	}
}

func (d *doctor) askReady(view SyncView) (int, error) {
	if p, ok := d.p.(inputDiscarder); ok {
		if err := p.DiscardInput(); err != nil {
			return 0, err
		}
	}
	if p, found := d.presenter(); found {
		return p.Ready(view, readyOptions, 0)
	}
	d.w.printf("\n%s\n", renderSync(view))
	if err := d.w.done(); err != nil {
		return 0, err
	}
	return d.p.Select(questionReady, readyOptions, 0)
}

func (d *doctor) syncUnattended(r drift.Report, s staged, choices map[drift.Finding]string) error {
	source, err := d.driftSource(s.kept)
	if err != nil {
		return err
	}
	planned, err := d.stagedPlan(s)
	if err != nil {
		return err
	}
	if s.empty() && filesToWrite(planned.Changes) == 0 && !slices.ContainsFunc(planned.Changes, onlyRecords) {
		st := &reviewState{report: r, source: source, staged: s, choices: choices}
		d.w.printf("%s", st.closing(driftView(r, source).Rows))
		return nil
	}
	source.changes, source.hidden = planned.Changes, planned.Hidden
	view, err := d.readyView(source, s, planned)
	if err != nil {
		return err
	}
	if len(view.Files) > 0 {
		d.w.printf("\n%s", renderSync(view))
	}
	return d.applyStaged(s)
}

func (d *doctor) applyStaged(s staged) error {
	if err := d.commit(s); err != nil {
		return err
	}
	e := d.engineWith(s)
	p, err := e.Plan(d.opt.Project, plan.Options{})
	if err != nil {
		return err
	}
	if d.opt.JSON {
		return d.applyPrinted(e, p)
	}
	notes := ReplacedOriginals(e, p)
	result, synced, err := e.Sync(d.opt.Project, plan.Options{})
	if err != nil {
		return undoable(result.SnapshotID, err)
	}
	if changedCodexHooks(synced) {
		notes = append(notes, noteCodexHooksLine)
	}
	clean, checkErr := d.matchesLibrary(s)
	if checkErr != nil {
		notes = append(notes, fmt.Sprintf(noteNotChecked, displayText(d.e.Env.Home, checkErr.Error())))
	}
	d.showSynced(SyncedView{Count: len(result.Written), AllInSync: clean, Snapshot: result.SnapshotID, Notes: notes})
	return nil
}

func (d *doctor) applyPrinted(e engine.Engine, p engine.Plan) error {
	if err := d.showPreview(p); err != nil {
		return err
	}
	for _, note := range ReplacedOriginals(e, p) {
		d.w.printf("%s\n", note)
	}
	synced, err := d.sync(e)
	if err != nil {
		return err
	}
	d.printNotes(synced)
	if changedCodexHooks(synced) {
		d.w.printf("%s\n", noteCodexHooksLine)
	}
	return nil
}

func (d *doctor) matchesLibrary(s staged) (bool, error) {
	e := d.e
	e.Acks = s.acks
	r, err := drift.Check(e, d.opt.Project)
	if err != nil {
		return false, err
	}
	return r.Clean(), nil
}

func (d *doctor) showSynced(v SyncedView) {
	if p, found := d.presenter(); found {
		p.Synced(v)
		return
	}
	d.w.printf("\n%s", renderSynced(v))
}

func undoable(snapshot string, err error) error {
	if err == nil || snapshot == "" {
		return err
	}
	return fmt.Errorf("%w; undo what was written with: %s%s", err, RestoreCommand, snapshot)
}

func (st *reviewState) declinedClosing() string {
	denied := map[library.ID]bool{}
	var needing kindCount
	other := false
	for _, f := range st.report.Findings {
		if st.choices[f] != choiceNo || !f.Kind.BlocksClean() {
			continue
		}
		if f.Kind != drift.KindAckRequired {
			other = true
			continue
		}
		if !denied[f.Item] {
			denied[f.Item] = true
			needing.add(st.source.kindLabel(f.Item))
		}
	}
	switch {
	case needing.total() == 1:
		return fmt.Sprintf(closingNeedsOKOne, needing.String())
	case needing.total() > 1:
		return fmt.Sprintf(closingNeedsOK, needing.String())
	case other:
		return closingDeclinedStands
	}
	return ""
}
