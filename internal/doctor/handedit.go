package doctor

import (
	"regexp"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/secrets"
)

const (
	handLeave     = "Decide later (this file is not synced until then)"
	handPull      = "Keep my edit, every agent gets it"
	handOverwrite = "Put the library version back"
	handRelease   = "Keep my edit, PromptStor stops managing it here"
	handRemove    = "Remove it anyway"

	warnSecretEdit      = "The hand edit in %s looks like it holds a secret. Keeping it stores that text in the library (%s) and keeps the item only in %s, written to %s.\n"
	warnLosesOne        = "%s loses this %s; its section is removed on the next sync.\n"
	warnLoseMany        = "%s lose this %s; their sections are removed on the next sync.\n"
	refuseProjectSecret = "The hand edit in %s looks like it holds a secret, and the project library is shared with the repository. It is left blocked: move the secret to an env variable first.\n"
	questionKeepSecret  = "Keep it anyway?"
	noteMovedSecret     = "The secret in %s was moved to a reference. Set %s in your environment; the file is rewritten to use the reference instead of the value.\n"
	noteHeaderVariable  = "%s holds the whole header value, for example Bearer followed by the token.\n"
	needsSetupRef       = "needs-setup:"
	envRef              = "env:"
)

var (
	envPlaceholder = regexp.MustCompile(`\$\{env:([A-Za-z_][A-Za-z0-9_]*)\}`)
	nonEnvChars    = regexp.MustCompile(`[^A-Za-z0-9]+`)
)

var (
	handEditOptions = []string{handLeave, handPull, handOverwrite}
	removalOptions  = []string{handLeave, handRelease, handRemove}
)

func (d *doctor) resolveHandEdit(f drift.Finding, s *staged, a asking) error {
	options := handEditOptions
	if f.Removal {
		options = removalOptions
	}
	view, err := a.handEdit(f)
	if err != nil {
		return err
	}
	at, err := d.ask(view, options, 0)
	if err != nil {
		return err
	}
	unit := plan.UnitRef{Path: f.Path, Key: f.Key}
	switch options[at] {
	case handLeave:
		s.unresolved++
	case handPull:
		return d.keepHandEdit(f, s, view)
	case handRelease:
		s.releaseUnits = append(s.releaseUnits, unit)
	case handOverwrite, handRemove:
		s.overwrite = append(s.overwrite, unit)
	}
	return nil
}

func (d *doctor) keepHandEdit(f drift.Finding, s *staged, view DecisionView) error {
	items, err := d.pullUnit(f)
	if err != nil {
		d.w.printf("cannot pull %s into the library: %v\n", d.path(f.Path), err)
		s.unresolved++
		return nil
	}
	if slices.ContainsFunc(items, func(si stagedItem) bool { return holdsSecret(si.it) }) {
		kept, err := d.keepSecret(f, items, view)
		if err != nil || !kept {
			s.unresolved++
			return err
		}
	}
	moved, err := d.moveSecrets(f, items, s)
	if err != nil {
		return err
	}
	if len(moved.all) > 0 {
		d.w.printf(noteMovedSecret, d.path(f.Path), strings.Join(moved.all, ", "))
		if len(moved.headers) > 0 {
			d.w.printf(noteHeaderVariable, strings.Join(moved.headers, ", "))
		}
		s.overwrite = append(s.overwrite, plan.UnitRef{Path: f.Path, Key: f.Key})
	}
	s.items = append(s.items, items...)
	return nil
}

func (d *doctor) keepSecret(f drift.Finding, items []stagedItem, view DecisionView) (bool, error) {
	if slices.ContainsFunc(items, func(si stagedItem) bool { return si.it.Layer == library.LayerProject }) {
		d.w.printf(refuseProjectSecret, d.path(f.Path))
		return false, nil
	}
	tools := strings.Split(f.Tool, ",")
	var stored, losing []string
	for i := range items {
		if !holdsSecret(items[i].it) {
			continue
		}
		losing = append(losing, d.receivers(items[i].it, tools)...)
		items[i].it.Targets = library.Targets{Include: slices.Clone(tools)}
		if path, err := library.ItemPath(items[i].dir, items[i].it); err == nil {
			stored = append(stored, d.path(path))
		}
	}
	d.w.printf(warnSecretEdit, d.path(f.Path), strings.Join(stored, ", "), strings.Join(tools, ", "), d.path(f.Path))
	slices.Sort(losing)
	switch losing = slices.Compact(losing); len(losing) {
	case 0:
	case 1:
		d.w.printf(warnLosesOne, losing[0], kindLabel(items[0].it.Kind))
	default:
		d.w.printf(warnLoseMany, strings.Join(losing, " and "), kindLabel(items[0].it.Kind))
	}
	return d.askYesNo(DecisionView{Position: view.Position, Title: view.Title, Where: view.Where, Detail: questionKeepSecret}, false)
}

func (d *doctor) receivers(it library.Item, except []string) []string {
	candidates := it.Targets.Include
	if len(candidates) == 0 {
		candidates = d.e.Config.Tools
	}
	var tools []string
	for _, tool := range candidates {
		if !slices.Contains(except, tool) && !slices.Contains(it.Targets.Exclude, tool) && d.supports(tool, it.Kind) {
			tools = append(tools, tool)
		}
	}
	return tools
}

func holdsSecret(it library.Item) bool {
	return secrets.ItemHoldsLiteral(it)
}
