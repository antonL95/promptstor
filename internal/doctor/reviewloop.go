package doctor

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
)

const (
	questionNext     = "What now?"
	optionDecide     = "Decide the %s"
	optionSyncLater  = "Sync the %s now, decide later"
	optionSync       = "Sync %s"
	optionSave       = "Save my choices"
	optionRecords    = "Update PromptStor's records (no files change)"
	optionShow       = "Show what would change"
	closingHeldOne   = "\n1 hand edit is left as it is; nothing is synced until it is resolved.\n"
	closingHeld      = "\n%d hand edits are left as they are; nothing is synced until they are resolved.\n"
	closingWaitOne   = "\n1 hand edit still waits for you; its file was not synced.\n"
	closingWait      = "\n%d hand edits still wait for you; their files were not synced.\n"
	closingNothing   = "\nNothing to do.\n"
	closingFixByHand = "\nNothing PromptStor can do here; fix these by hand.\n"
	choiceYes        = "yes"
	choiceNo         = "no"
)

type reviewAction int

const (
	reviewDecide reviewAction = iota
	reviewSync
	reviewSave
	reviewShow
	reviewCancel
)

type reviewOption struct {
	label  string
	action reviewAction
}

type reviewState struct {
	report  drift.Report
	source  driftSource
	staged  staged
	choices map[drift.Finding]string
}

func (st *reviewState) undecided() []drift.Finding {
	var open []drift.Finding
	for _, f := range st.report.Findings {
		if _, answered := st.choices[f]; !answered && asksDecision(f, st.source.kept) {
			open = append(open, f)
		}
	}
	return open
}

func (st *reviewState) heldEdits() int {
	held := st.staged.unresolved
	for _, f := range st.undecided() {
		if f.Kind == drift.KindHandEdit {
			held++
		}
	}
	return held
}

func (st *reviewState) exitCode() int {
	if st.heldEdits() > 0 {
		return 1
	}
	return 0
}

func (st *reviewState) unrecorded(changes []plan.FileChange) bool {
	return !st.report.Clean() && slices.ContainsFunc(changes, onlyRecords)
}

func onlyRecords(c plan.FileChange) bool {
	return c.Blocked == "" && c.Op == plan.OpNoop && len(c.Record)+len(c.Removed)+len(c.Retagged) > 0
}

func (st *reviewState) menu(changes []plan.FileChange) []reviewOption {
	files := filesToWrite(changes)
	var menu []reviewOption
	open := len(st.undecided())
	if open > 0 {
		menu = append(menu, reviewOption{fmt.Sprintf(optionDecide, counted(open, "thing")), reviewDecide})
	}
	switch {
	case files > 0 && open > 0:
		menu = append(menu, reviewOption{fmt.Sprintf(optionSyncLater, counted(files, "file")), reviewSync})
	case files > 0:
		menu = append(menu, reviewOption{fmt.Sprintf(optionSync, counted(files, "file")), reviewSync})
	case !st.staged.empty() || st.staged.keptChanged:
		menu = append(menu, reviewOption{optionSave, reviewSave})
	case st.unrecorded(changes):
		menu = append(menu, reviewOption{optionRecords, reviewSave})
	}
	if len(menu) == 0 {
		return nil
	}
	return append(menu, reviewOption{optionShow, reviewShow}, reviewOption{optionCancel, reviewCancel})
}

func (d *doctor) reviewLoop(r drift.Report, kept policy.KeptCopies) (int, error) {
	source, err := d.driftSource(kept)
	if err != nil {
		return 0, err
	}
	st := &reviewState{report: r, source: source, staged: newStaged(d.e.Acks.List, kept), choices: map[drift.Finding]string{}}
	st.source.choices = st.choices
	for {
		planned, err := d.stagedPlan(st.staged)
		if err != nil {
			return 0, err
		}
		st.source.changes, st.source.hidden = planned.Changes, planned.Hidden
		view := driftView(st.report, st.source)
		menu := st.menu(planned.Changes)
		if d.opt.DryRun || len(menu) == 0 {
			return d.closeReview(view, st, len(menu) > 0)
		}
		at, err := d.askDrift(view, menu)
		if err != nil {
			return 0, err
		}
		switch menu[at].action {
		case reviewDecide:
			err = d.decideOpen(st)
		case reviewShow:
			err = d.showPreview(planned)
		case reviewSync:
			var confirmed bool
			if confirmed, err = d.confirmSync(st, planned); confirmed {
				return d.finishReview(st, d.syncStaged(st.staged))
			}
		case reviewSave:
			return d.finishReview(st, d.saveChoices(st.staged, st.unrecorded(planned.Changes)))
		case reviewCancel:
			return st.exitCode(), nil
		}
		if err != nil {
			return 0, err
		}
	}
}

func (d *doctor) stagedPlan(s staged) (engine.Plan, error) {
	promoted, err := d.promote(s.grants)
	if err != nil {
		return engine.Plan{}, err
	}
	e := d.engineWith(s)
	e.Builtins = append(slices.Clone(e.Builtins), itemsOf(slices.Concat(s.items, promoted))...)
	return e.Plan(d.opt.Project, plan.Options{})
}

func itemsOf(staged []stagedItem) []library.Item {
	items := make([]library.Item, len(staged))
	for at, si := range staged {
		items[at] = si.it
	}
	return items
}

func (d *doctor) askDrift(view DriftView, menu []reviewOption) (int, error) {
	if p, ok := d.p.(inputDiscarder); ok {
		if err := p.DiscardInput(); err != nil {
			return 0, err
		}
	}
	labels := make([]string, len(menu))
	for at, option := range menu {
		labels[at] = option.label
	}
	if p, found := d.presenter(); found {
		return p.Drift(view, labels, 0)
	}
	d.w.printf("%s\n", renderDrift(view))
	if err := d.w.done(); err != nil {
		return 0, err
	}
	return d.p.Select(questionNext, labels, 0)
}

func (d *doctor) closeReview(view DriftView, st *reviewState, actionable bool) (int, error) {
	if p, found := d.presenter(); found {
		if _, err := p.Drift(view, nil, 0); err != nil {
			return 0, err
		}
	} else {
		d.w.printf("%s", renderDrift(view))
	}
	switch {
	case actionable:
		d.w.printf(noteDryRun)
	case st.heldEdits() > 0:
		d.printHeld(st.heldEdits(), closingHeldOne, closingHeld)
	case st.declinedClosing() != "":
		d.w.printf("%s", st.declinedClosing())
	case slices.ContainsFunc(view.Rows, func(row DriftRow) bool { return row.Group == DriftFixByHand }):
		d.w.printf(closingFixByHand)
	default:
		d.w.printf(closingNothing)
	}
	return st.exitCode(), nil
}

func (d *doctor) finishReview(st *reviewState, err error) (int, error) {
	if err != nil {
		return 0, err
	}
	if held := st.heldEdits(); held > 0 {
		d.printHeld(held, closingWaitOne, closingWait)
	}
	return st.exitCode(), nil
}

func (d *doctor) printHeld(held int, one, many string) {
	if held == 1 {
		d.w.printf("%s", one)
		return
	}
	d.w.printf(many, held)
}

func (d *doctor) decideOpen(st *reviewState) error {
	open := st.undecided()
	asked := 0
	for at, f := range open {
		before := st.staged
		before.acks.List = slices.Clone(before.acks.List)
		if asksDecision(f, st.staged.kept) {
			asked++
		}
		a := asking{source: st.source, position: positionAt(asked, f, open[at+1:], st.staged.kept)}
		if err := d.resolve(f, &st.staged, a); err != nil {
			return err
		}
		st.choices[f] = choiceMade(f, before, st.staged)
	}
	return nil
}

func choiceMade(f drift.Finding, before, after staged) string {
	if f.Kind == drift.KindHandEdit {
		return handEditChoice(f, before, after)
	}
	if len(after.grants) > len(before.grants) || len(after.release) > len(before.release) || !slices.Equal(after.acks.List, before.acks.List) {
		return choiceYes
	}
	return choiceNo
}

func handEditChoice(f drift.Finding, before, after staged) string {
	switch {
	case after.unresolved > before.unresolved:
		return handLeave
	case len(after.releaseUnits) > len(before.releaseUnits):
		return handRelease
	case len(after.items) > len(before.items) || len(after.overwrite) == len(before.overwrite):
		return cmp.Or(after.keepLabel, handPull)
	case f.Removal:
		return handRemove
	}
	return cmp.Or(after.replaceLabel, handOverwrite)
}

func (d *doctor) syncStaged(s staged) error {
	if err := d.saveKept(s); err != nil {
		return err
	}
	return d.applyStaged(s)
}

func (d *doctor) saveChoices(s staged, unrecorded bool) error {
	if s.empty() && !unrecorded {
		return d.saveKept(s)
	}
	return d.syncStaged(s)
}
