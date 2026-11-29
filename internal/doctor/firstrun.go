package doctor

import (
	"fmt"
	"slices"

	"github.com/antonL95/promptstor/internal/config"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
)

type firstRunState struct {
	found      []detected
	scopes     []scopeImports
	primary    string
	selected   []string
	counts     map[string]int
	cands      []*candidate
	choices    *firstRunChoices
	moves      []*move
	adoption   adoption
	snapshot   string
	external   []string
	comparison []drift.Finding
	plan       engine.Plan
	importAcks *policy.Acks
	share      map[string]bool
	winners    map[string]string
}

func (d *doctor) firstRun(s *firstRunState) (int, error) {
	d.w.printf("PromptStor doctor: first run\n\n")
	s.found = d.detect()
	d.printDetected(s.found)
	installed := installedTools(s.found)
	if len(installed) == 0 {
		d.w.printf(noToolsDetected)
		return 0, nil
	}
	if err := d.discover(s); err != nil {
		return 0, err
	}
	s.comparison = d.printComparison(s.scopes)
	if err := d.settle(s); err != nil {
		return 0, err
	}
	if err := d.confirmSummary(s); err != nil {
		return 0, err
	}
	for _, step := range []func(*firstRunState) error{d.snapshot, d.writeLibrary} {
		if err := step(s); err != nil {
			return 0, err
		}
	}
	return d.planAndApply(s, s.configure())
}

func (d *doctor) confirmSummary(s *firstRunState) error {
	if d.opt.DryRun {
		d.w.printf("\n%s", renderSummary(s.choices))
		return nil
	}
	apply, err := d.summaryLoop(s)
	if err == nil && !apply {
		return ErrCancelled
	}
	return err
}

func (d *doctor) settle(s *firstRunState) error {
	choices, err := d.decide(s)
	if err != nil {
		return err
	}
	choices.apply()
	s.choices = choices
	moves, err := d.collectMoves(s.scopes, s.cands, s.selected, s.external)
	if err != nil {
		return err
	}
	s.moves = moves
	if err := d.prepareMoves(s.moves, false); err != nil {
		return err
	}
	choices.moved = movedRules(s.moves)
	return nil
}

func movedRules(moves []*move) int {
	moved := 0
	for _, m := range moves {
		if m.after == nil {
			continue
		}
		for _, r := range m.rules {
			if r.owner.kept() {
				moved++
			}
		}
	}
	return moved
}

func (d *doctor) discover(s *firstRunState) error {
	installed := installedTools(s.found)
	scopes, err := d.importAll(installed)
	if err != nil {
		return err
	}
	s.scopes = scopes
	s.counts = itemCounts(scopes, d.ownAreas(s.found))
	if s.primary, err = d.choosePrimary(installed, s.counts); err != nil {
		return err
	}
	s.selected, err = d.selectTools(installed, s.primary)
	return err
}

func (s *firstRunState) isExternal(path string) bool {
	return plan.External(s.external, path)
}

func (d *doctor) snapshot(s *firstRunState) error {
	if d.opt.DryRun {
		d.w.printf("\ndry run: no snapshot is taken\n")
		return nil
	}
	entries := d.snapshotEntries(s.found)
	entries = mergeEntries(entries, d.changedFileEntries(s))
	entries = mergeEntries(entries, s.choices.replacedEntries())
	id, err := d.takeEntries(entries)
	if err != nil {
		return fmt.Errorf("take the first-run snapshot, nothing was written: %w", err)
	}
	s.snapshot = id
	d.w.printf("\nfirst-run snapshot %s (undo everything with: promptstor restore %s)\n", id, id)
	return nil
}

func (d *doctor) writeLibrary(s *firstRunState) error {
	if err := d.storeLibrary(s.cands); err != nil {
		return err
	}
	if err := d.acknowledgeImported(s); err != nil {
		return err
	}
	return d.prepareMoves(s.moves, true)
}

func (s *firstRunState) configure() config.Config {
	cfg := config.Config{Version: 1, Primary: s.primary, Tools: s.selected, Adopted: s.adoption.adopt, External: s.external}
	cfg.EditGuards, cfg.RegisterMCP = s.choices.guards, s.choices.registerMCP
	return cfg
}

func (d *doctor) planAndApply(s *firstRunState, cfg config.Config) (int, error) {
	e, err := d.engineFor(cfg)
	if err != nil {
		return 0, err
	}
	if d.opt.DryRun {
		e.Builtins = append(slices.Clone(e.Builtins), storedItems(s.cands)...)
	}
	if s.importAcks != nil {
		e.Acks = *s.importAcks
	}
	p, err := e.Plan(d.opt.Project, plan.Options{})
	if err != nil {
		return 0, err
	}
	s.plan = p
	if d.opt.DryRun {
		if err := d.printPreview(s, p); err != nil {
			return 0, err
		}
		d.w.printf("\ndry run: nothing was written\n")
		return 0, nil
	}
	if err := d.saveImportAcks(s); err != nil {
		return 0, err
	}
	if err := d.applyFiles(s); err != nil {
		return 0, err
	}
	synced, err := d.sync(e)
	if err != nil {
		return 0, err
	}
	if synced, err = d.converge(cfg, synced); err != nil {
		return 0, err
	}
	cfg.FirstRunSnapshot = s.snapshot
	if err := cfg.Save(e.Env.ConfigFile()); err != nil {
		return 0, err
	}
	d.printNotes(synced)
	if changedCodexHooks(synced) {
		d.w.printf("Note: %s.\n", noteCodexHooks)
	}
	return 0, nil
}

func (d *doctor) converge(cfg config.Config, synced engine.Plan) (engine.Plan, error) {
	e, err := d.engineFor(cfg)
	if err != nil {
		return synced, err
	}
	p, err := e.Plan(d.opt.Project, plan.Options{})
	if err != nil || !slices.ContainsFunc(p.Changes, writes) {
		return synced, err
	}
	again, err := d.sync(e)
	if err != nil {
		return synced, err
	}
	synced.Changes = append(synced.Changes, again.Changes...)
	return synced, nil
}

func writes(c plan.FileChange) bool {
	return c.Blocked == "" && (c.Op != plan.OpNoop || len(c.Removed) > 0)
}

func (d *doctor) sync(e engine.Engine) (engine.Plan, error) {
	result, p, err := e.Sync(d.opt.Project, plan.Options{})
	if result.SnapshotID != "" {
		d.w.printf("snapshot %s\n", result.SnapshotID)
	}
	for _, path := range result.Written {
		d.w.printf("wrote %s\n", path)
	}
	return p, err
}
