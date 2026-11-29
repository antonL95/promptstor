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

const noteDryRun = "\ndry run: nothing was written\n"

type firstRunState struct {
	found      []detected
	scopes     []scopeImports
	primary    string
	selected   []string
	counts     map[string]int
	cands      []*candidate
	choices    *firstRunChoices
	moves      []*move
	adopted    []string
	snapshot   string
	comparison []drift.Finding
	plan       engine.Plan
	importAcks *policy.Acks
	share      map[string]bool
	winners    map[string]string
}

func (d *doctor) firstRun(s *firstRunState) (int, error) {
	d.quiet = !d.opt.Details
	if err := d.progress(titleLooking, true, func() error {
		s.found = d.detect()
		return nil
	}); err != nil {
		return 0, err
	}
	if d.opt.Details {
		d.w.printf("PromptStor doctor: first run\n\n")
		d.printDetected(s.found)
	}
	installed := installedTools(s.found)
	if len(installed) == 0 {
		d.w.printf(noToolsDetected)
		return 0, nil
	}
	if d.opt.Details {
		d.w.printf("\n")
	}
	d.introduce(installed)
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
	if d.opt.DryRun && !d.opt.Details && !d.opt.JSON {
		d.w.printf(noteDryRun)
		return 0, nil
	}
	return 0, s.undoable(d.backUpAndWrite(s))
}

func (d *doctor) backUpAndWrite(s *firstRunState) error {
	var synced engine.Plan
	title := fmt.Sprintf(titleWriting, counted(len(s.selected), "agent"))
	if err := d.progress(title, false, func() error {
		if err := d.snapshot(s); err != nil {
			return err
		}
		var err error
		synced, err = d.writeAndSync(s)
		return err
	}); err != nil {
		return err
	}
	if !d.opt.DryRun {
		d.printResult(s, synced)
	}
	return d.w.done()
}

func (d *doctor) writeAndSync(s *firstRunState) (engine.Plan, error) {
	if err := d.writeLibrary(s); err != nil {
		return engine.Plan{}, err
	}
	return d.planAndApply(s, s.configure())
}

func (d *doctor) printResult(s *firstRunState, synced engine.Plan) {
	if !d.quiet {
		d.printNotes(synced)
	}
	if p, found := d.presenter(); found {
		p.Result(resultView(s.choices, synced, s.snapshot))
		return
	}
	d.w.printf("\n%s", renderResult(s.choices, synced, s.snapshot))
	if changedCodexHooks(synced) {
		d.w.printf("\nNote: %s.\n", NoteCodexHooks)
	}
}

func (d *doctor) introduce(installed []string) {
	if p, found := d.presenter(); found {
		p.Intro(preferredNames(installed))
		return
	}
	d.w.printf("%s\n", foundLine(installed))
}

func (s *firstRunState) undoable(err error) error {
	if err == nil || s.snapshot == "" {
		return err
	}
	return fmt.Errorf("%w; undo what was written with: promptstor restore %s", err, s.snapshot)
}

func preferredNames(installed []string) []string {
	names := make([]string, len(installed))
	for i, tool := range byPreference(installed) {
		names[i] = agentName(tool)
	}
	return names
}

func foundLine(installed []string) string {
	names := preferredNames(installed)
	noun := "coding agents"
	if len(names) == 1 {
		noun = "coding agent"
	}
	return fmt.Sprintf("PromptStor found %d %s: %s.", len(names), noun, joinNames(names))
}

func byPreference(tools []string) []string {
	sorted := slices.Clone(tools)
	slices.SortStableFunc(sorted, func(a, b string) int { return preferenceRank(a) - preferenceRank(b) })
	return sorted
}

func (d *doctor) confirmSummary(s *firstRunState) error {
	if p, found := d.presenter(); found && d.opt.DryRun && !d.opt.Yes {
		_, err := p.Summary(summaryView(s.choices), nil, 0)
		return err
	}
	if d.opt.DryRun || d.opt.Yes {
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
	choices.home = d.e.Env.Home
	s.choices = choices
	moves, blocked, err := d.collectMoves(s.scopes, s.cands, s.selected)
	if err != nil {
		return err
	}
	s.moves, choices.blocked = moves, blocked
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
	var scopes []scopeImports
	title := fmt.Sprintf(titleReading, possessiveAgents(len(installed)))
	if err := d.progress(title, true, func() error {
		var err error
		scopes, err = d.importAll(installed)
		return err
	}); err != nil {
		return err
	}
	s.scopes = scopes
	s.counts = itemCounts(scopes, d.ownAreas(s.found))
	var err error
	if s.primary, err = d.choosePrimary(installed, s.counts); err != nil {
		return err
	}
	s.selected, err = d.selectTools(installed, s.primary)
	return err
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
	if !d.quiet {
		d.w.printf("\nfirst-run snapshot %s\n", id)
	}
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
	cfg := config.Config{Version: 1, Primary: s.primary, Tools: s.selected, Adopted: s.adopted, Replaced: s.choices.replacedFiles()}
	cfg.EditGuards, cfg.RegisterMCP = s.choices.guards, s.choices.registerMCP
	return cfg
}

func (d *doctor) planAndApply(s *firstRunState, cfg config.Config) (engine.Plan, error) {
	var none engine.Plan
	e, err := d.engineFor(cfg)
	if err != nil {
		return none, err
	}
	if d.opt.DryRun {
		e.Builtins = append(slices.Clone(e.Builtins), storedItems(s.cands)...)
	}
	if s.importAcks != nil {
		e.Acks = *s.importAcks
	}
	p, err := e.Plan(d.opt.Project, plan.Options{})
	if err != nil {
		return none, err
	}
	s.plan = p
	if d.opt.DryRun {
		if err := d.printPreview(s, p); err != nil {
			return none, err
		}
		d.w.printf(noteDryRun)
		return none, nil
	}
	if err := d.saveImportAcks(s); err != nil {
		return none, err
	}
	if err := d.applyFiles(s); err != nil {
		return none, err
	}
	synced, err := d.sync(e)
	if err != nil {
		return none, err
	}
	if synced, err = d.converge(cfg, synced); err != nil {
		return none, err
	}
	cfg.FirstRunSnapshot = s.snapshot
	if err := cfg.Save(e.Env.ConfigFile()); err != nil {
		return none, err
	}
	if s.choices.problems, err = d.problems(cfg, s.importAcks); err != nil {
		return none, err
	}
	return synced, nil
}

func (d *doctor) problems(cfg config.Config, acks *policy.Acks) ([]drift.Finding, error) {
	e, err := d.engineFor(cfg)
	if err != nil {
		return nil, err
	}
	if acks != nil && d.opt.Reconfigure == nil {
		e.Acks = *acks
	}
	r, err := drift.Check(e, d.opt.Project)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(r.Findings, func(f drift.Finding) bool { return !f.Kind.BlocksClean() }), nil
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
	if d.quiet {
		return p, err
	}
	if result.SnapshotID != "" {
		d.w.printf("snapshot %s\n", result.SnapshotID)
	}
	for _, path := range result.Written {
		d.w.printf("wrote %s\n", d.path(path))
	}
	return p, err
}
