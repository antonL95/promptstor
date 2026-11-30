package doctor

import (
	"fmt"
	"slices"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
	"github.com/antonL95/promptstor/internal/preview"
)

const questionSync = "Sync now?"

type staged struct {
	items        []stagedItem
	grants       []drift.Finding
	acks         policy.Acks
	ackChanged   bool
	unresolved   int
	release      []library.ID
	overwrite    []plan.UnitRef
	releaseUnits []plan.UnitRef
	variables    *variableNamer
	kept         policy.KeptCopies
	keptChanged  bool
	keepLabel    string
	replaceLabel string
}

type stagedItem struct {
	dir string
	it  library.Item
}

func (s staged) empty() bool {
	return len(s.items) == 0 && len(s.grants) == 0 && !s.ackChanged && len(s.release) == 0 && len(s.overwrite) == 0 && len(s.releaseUnits) == 0
}

func (d *doctor) review() (int, error) {
	r, err := drift.Check(d.e, d.opt.Project)
	if err != nil {
		return 0, err
	}
	if d.opt.JSON {
		if err := d.showJSONDrift(r); err != nil {
			return 0, err
		}
	}
	kept, err := policy.LoadKeptCopies(d.e.Env.KeptCopiesPath())
	if err != nil {
		return 0, err
	}
	if d.opt.Yes || d.opt.JSON {
		return d.reviewInOrder(r, kept)
	}
	return d.reviewLoop(r, kept)
}

func newStaged(acks []policy.Ack, kept policy.KeptCopies) staged {
	return staged{acks: policy.Acks{List: slices.Clone(acks)}, kept: kept}
}

func (d *doctor) reviewInOrder(r drift.Report, kept policy.KeptCopies) (int, error) {
	if !d.opt.JSON {
		if err := d.showDrift(r, kept); err != nil {
			return 0, err
		}
	}
	s := newStaged(d.e.Acks.List, kept)
	if err := d.resolveAll(r, &s); err != nil {
		return 0, err
	}
	if err := d.saveKept(s); err != nil {
		return 0, err
	}
	if s.unresolved > 0 {
		d.printHeld(s.unresolved, closingHeldOne, closingHeld)
		return 1, nil
	}
	if r.Clean() && s.empty() {
		d.w.printf(closingNothing)
		return 0, nil
	}
	if d.opt.DryRun {
		d.w.printf(noteDryRun)
		return 0, nil
	}
	ok, err := d.p.Confirm(questionSync, d.opt.Yes)
	if err != nil || !ok {
		return 0, err
	}
	return 0, d.applyStaged(s)
}

func (d *doctor) saveKept(s staged) error {
	if !s.keptChanged || d.opt.DryRun {
		return nil
	}
	return s.kept.Save(d.e.Env.KeptCopiesPath())
}

func (d *doctor) engineWith(s staged) engine.Engine {
	e := d.e
	e.Acks = s.acks
	e.Release = s.release
	e.Overwrite = s.overwrite
	e.ReleaseUnits = s.releaseUnits
	return e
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
		d.w.printf("Note: %s.\n", NoteCodexHooks)
	}
	return nil
}

func (d *doctor) showPreview(p engine.Plan) error {
	if d.w.err != nil {
		return nil
	}
	_, err := preview.Plan(d.w.w, p, preview.Options{Diffs: true})
	return err
}

func (d *doctor) showJSONDrift(r drift.Report) error {
	if err := d.render(r); err != nil {
		return err
	}
	d.reportNotes(r)
	return nil
}

func (d *doctor) showDrift(r drift.Report, kept policy.KeptCopies) error {
	source, err := d.driftSource(kept)
	if err != nil {
		return err
	}
	d.w.printf("%s", renderDrift(driftView(r, source)))
	return d.w.done()
}

func (d *doctor) reportNotes(r drift.Report) {
	plugins := false
	for _, f := range r.Findings {
		switch {
		case f.Kind == drift.KindSymlinked:
			d.w.printf(noteSymlinkFormat, d.path(f.Path))
		case f.Kind == drift.KindForeign && pluginForeign(f.Tool, f.Name):
			plugins = true
		}
	}
	if plugins {
		d.w.printf("Note: %s.\n", noteAntigravity)
	}
}

func (d *doctor) resolveAll(r drift.Report, s *staged) error {
	source := driftSource{home: d.e.Env.Home}
	if !d.opt.JSON {
		built, err := d.driftSource(s.kept)
		if err != nil {
			return err
		}
		source = built
	}
	asked := 0
	for at, f := range r.Findings {
		if asksDecision(f, s.kept) {
			asked++
		}
		a := asking{source: source, position: positionAt(asked, f, r.Findings[at+1:], s.kept)}
		if err := d.resolve(f, s, a); err != nil {
			return err
		}
	}
	return nil
}

func remembered(f drift.Finding) bool {
	return (f.Kind == drift.KindSharedConflict || f.Kind == drift.KindInfo) && adapter.AdoptedCopy(f.Detail) && f.OverridesHash != ""
}

func positionAt(asked int, current drift.Finding, rest []drift.Finding, kept policy.KeptCopies) string {
	counted := map[policy.KeptCopy]bool{}
	if remembered(current) {
		counted[copyDecision(current)] = true
	}
	total := asked
	for _, next := range rest {
		if !asksDecision(next, kept) {
			continue
		}
		if remembered(next) {
			if counted[copyDecision(next)] {
				continue
			}
			counted[copyDecision(next)] = true
		}
		total++
	}
	return positionOf(asked, total)
}

func (d *doctor) resolve(f drift.Finding, s *staged, a asking) error {
	switch f.Kind {
	case drift.KindHandEdit:
		return d.resolveHandEdit(f, s, a)
	case drift.KindRuntimeGrant:
		ok, err := d.askYesNo(a.grant(f), false)
		if err != nil {
			return err
		}
		if ok {
			s.grants = append(s.grants, f)
		}
	case drift.KindAckRequired:
		ok, err := d.askYesNo(a.ack(f), false)
		if err != nil {
			return err
		}
		if ok {
			return d.acknowledge(f, s)
		}
	case drift.KindSharedConflict, drift.KindInfo:
		return d.resolveCopy(f, s, a)
	}
	return nil
}

func copyDecision(f drift.Finding) policy.KeptCopy {
	return policy.KeptCopy{ItemID: f.Item, Copy: f.Copy, Overrides: f.OverridesHash}
}

func asksAboutCopy(f drift.Finding, kept policy.KeptCopies) bool {
	adopted := adapter.AdoptedCopy(f.Detail)
	if f.Copy == "" || f.Kind == drift.KindInfo && !adopted {
		return false
	}
	return !adopted || !kept.Has(copyDecision(f))
}

func (d *doctor) resolveCopy(f drift.Finding, s *staged, a asking) error {
	if !asksAboutCopy(f, s.kept) {
		return nil
	}
	adopted, decision := adapter.AdoptedCopy(f.Detail), copyDecision(f)
	ok, err := d.askYesNo(a.copyOf(f), !adopted)
	switch {
	case err != nil:
		return err
	case ok:
		s.release = append(s.release, f.Item)
	case adopted && !d.opt.Yes && decision.Overrides != "":
		s.kept.Add(decision)
		s.keptChanged = true
	}
	return nil
}

func (d *doctor) acknowledge(f drift.Finding, s *staged) error {
	merged, _, err := d.e.Library(d.opt.Project)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(merged.Items, func(it library.Item) bool { return it.ID == f.Item })
	if at < 0 {
		return fmt.Errorf("acknowledge %s: item %s is not in the library", f.Name, f.Item)
	}
	s.acks.Add(policy.Ack{ItemID: f.Item, Tool: f.Tool, Hash: library.ContentHash(merged.Items[at]), At: d.now().UTC()})
	s.ackChanged = true
	return nil
}

func (d *doctor) writeMissingIDs(acks []policy.Ack) error {
	before, _, err := d.e.Library(d.opt.Project)
	if err != nil {
		return err
	}
	renamed, _, err := d.e.WriteMissingIDs(d.opt.Project)
	if err != nil || len(renamed) == 0 {
		return err
	}
	after, _, err := d.e.Library(d.opt.Project)
	if err != nil {
		return err
	}
	hashes := func(m library.Merged) map[library.ID]string {
		byID := map[library.ID]string{}
		for _, it := range m.Items {
			byID[it.ID] = library.ContentHash(it)
		}
		return byID
	}
	old, current := hashes(before), hashes(after)
	for i, ack := range acks {
		if id, found := renamed[ack.ItemID]; found && ack.Hash == old[ack.ItemID] {
			acks[i].ItemID, acks[i].Hash = id, current[id]
		}
	}
	return nil
}

func (d *doctor) commit(s staged) error {
	if err := d.writeMissingIDs(s.acks.List); err != nil {
		return err
	}
	items := slices.Clone(s.items)
	promoted, err := d.promote(s.grants)
	if err != nil {
		return err
	}
	items = append(items, promoted...)
	for _, si := range items {
		if _, err := library.WriteItem(si.dir, si.it); err != nil {
			return err
		}
	}
	if s.ackChanged {
		return s.acks.Save(d.e.Env.AcksPath())
	}
	return nil
}
