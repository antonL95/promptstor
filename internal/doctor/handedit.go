package doctor

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/secrets"
)

const (
	questionHandEdit = "%s was changed outside PromptStor (%s). What should happen?"
	handLeave        = "Leave it blocked"
	handPull         = "Keep the hand edit (pull it into the library)"
	handOverwrite    = "Overwrite with the library"
	handRelease      = "Keep the hand edit (stop managing it)"
	handRemove       = "Remove it anyway"

	warnSecretEdit      = "The hand edit in %s looks like it holds a secret. Keeping it stores that text in the library (%s) and keeps the item only in %s, written to %s.\n"
	refuseProjectSecret = "The hand edit in %s looks like it holds a secret, and the project library is shared with the repository. It is left blocked: move the secret to an env variable first.\n"
	questionKeepSecret  = "Keep it anyway?"
	noteMovedSecret     = "The secret in %s was moved to a reference. Set %s in your environment; the file is rewritten to use the reference instead of the value.\n"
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

func (d *doctor) resolveHandEdit(f drift.Finding, s *staged) error {
	options := handEditOptions
	if f.Removal {
		options = removalOptions
	}
	at, err := d.p.Select(fmt.Sprintf(questionHandEdit, f.Path, f.Detail), options, 0)
	if err != nil {
		return err
	}
	unit := plan.UnitRef{Path: f.Path, Key: f.Key}
	switch options[at] {
	case handLeave:
		s.unresolved++
	case handPull:
		return d.keepHandEdit(f, s)
	case handRelease:
		s.releaseUnits = append(s.releaseUnits, unit)
	case handOverwrite, handRemove:
		s.overwrite = append(s.overwrite, unit)
	}
	return nil
}

func (d *doctor) keepHandEdit(f drift.Finding, s *staged) error {
	items, err := d.pullUnit(f)
	if err != nil {
		d.w.printf("cannot pull %s into the library: %v\n", f.Path, err)
		s.unresolved++
		return nil
	}
	if slices.ContainsFunc(items, func(si stagedItem) bool { return holdsSecret(si.it) }) {
		kept, err := d.keepSecret(f, items)
		if err != nil || !kept {
			s.unresolved++
			return err
		}
	}
	if moved := d.moveSecrets(f, items); len(moved) > 0 {
		d.w.printf(noteMovedSecret, f.Path, strings.Join(moved, ", "))
		s.overwrite = append(s.overwrite, plan.UnitRef{Path: f.Path, Key: f.Key})
	}
	s.items = append(s.items, items...)
	return nil
}

func (d *doctor) moveSecrets(f drift.Finding, items []stagedItem) []string {
	var raw []byte
	if entry, err := d.ownedEntry(f); err == nil {
		if doc, err := os.ReadFile(entry.Path); err == nil {
			raw, _, _ = plan.ExtractUnit(entry.Unit, doc, entry.Key, true)
		}
	}
	var moved []string
	for i := range items {
		server := items[i].it.MCP
		if server == nil {
			continue
		}
		copied := *server
		copied.Env, moved = toEnvRefs(copied.Env, moved)
		copied.Headers, moved = toEnvRefs(copied.Headers, moved)
		for _, text := range append([]string{copied.Command, copied.URL}, copied.Args...) {
			for _, match := range envPlaceholder.FindAllStringSubmatch(text, -1) {
				if !bytes.Contains(raw, []byte(match[1])) && !slices.Contains(moved, match[1]) {
					moved = append(moved, match[1])
				}
			}
		}
		items[i].it.MCP = &copied
	}
	slices.Sort(moved)
	return slices.Compact(moved)
}

func toEnvRefs(values map[string]library.Value, moved []string) (map[string]library.Value, []string) {
	if len(values) == 0 {
		return values, moved
	}
	out := maps.Clone(values)
	for name, value := range values {
		if strings.HasPrefix(value.Ref, needsSetupRef) {
			variable := envVariable(name)
			out[name] = library.Value{Ref: envRef + variable}
			moved = append(moved, variable)
		}
	}
	return out, moved
}

func envVariable(name string) string {
	return strings.ToUpper(strings.Trim(nonEnvChars.ReplaceAllString(name, "_"), "_"))
}

func (d *doctor) keepSecret(f drift.Finding, items []stagedItem) (bool, error) {
	if slices.ContainsFunc(items, func(si stagedItem) bool { return si.it.Layer == library.LayerProject }) {
		d.w.printf(refuseProjectSecret, f.Path)
		return false, nil
	}
	tools := strings.Split(f.Tool, ",")
	var stored []string
	for i := range items {
		items[i].it.Targets = library.Targets{Include: slices.Clone(tools)}
		if path, err := library.ItemPath(items[i].dir, items[i].it); err == nil {
			stored = append(stored, path)
		}
	}
	d.w.printf(warnSecretEdit, f.Path, strings.Join(stored, ", "), strings.Join(tools, ", "), f.Path)
	return d.p.Confirm(questionKeepSecret, false)
}

func holdsSecret(it library.Item) bool {
	return secrets.ItemHoldsLiteral(it)
}
