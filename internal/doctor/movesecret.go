package doctor

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
)

type movedSecrets struct {
	all, headers []string
}

type variableNamer struct{ taken map[string]bool }

func (d *doctor) variableNamer(s *staged) (*variableNamer, error) {
	if s.variables != nil {
		return s.variables, nil
	}
	merged, _, err := d.e.Library(d.opt.Project)
	if err != nil {
		return nil, err
	}
	n := &variableNamer{taken: map[string]bool{}}
	for _, it := range merged.Items {
		if it.MCP == nil {
			continue
		}
		for _, value := range slices.Concat(slices.Collect(maps.Values(it.MCP.Env)), slices.Collect(maps.Values(it.MCP.Headers))) {
			if name, found := strings.CutPrefix(value.Ref, envRef); found {
				n.taken[name] = true
			}
		}
	}
	s.variables = n
	return n, nil
}

func (n *variableNamer) name(server, field string) string {
	base := envVariable(server) + "_" + envVariable(field)
	name := base
	for i := 2; n.taken[name]; i++ {
		name = fmt.Sprintf("%s_%d", base, i)
	}
	n.taken[name] = true
	return name
}

func (d *doctor) moveSecrets(f drift.Finding, items []stagedItem, s *staged) (movedSecrets, error) {
	var raw []byte
	if entry, err := d.ownedEntry(f); err == nil {
		if doc, err := os.ReadFile(entry.Path); err == nil {
			raw, _, _ = plan.ExtractUnit(entry.Unit, doc, entry.Key, true)
		}
	}
	var moved movedSecrets
	for i := range items {
		server := items[i].it.MCP
		if server == nil {
			continue
		}
		namer, err := d.variableNamer(s)
		if err != nil {
			return movedSecrets{}, err
		}
		copied := *server
		var headers []string
		copied.Env, moved.all = toEnvRefs(copied.Env, items[i].it.Name, namer, moved.all)
		copied.Headers, headers = toEnvRefs(copied.Headers, items[i].it.Name, namer, nil)
		moved.all = append(moved.all, headers...)
		moved.headers = append(moved.headers, headers...)
		for _, text := range append([]string{copied.Command, copied.URL}, copied.Args...) {
			for _, match := range envPlaceholder.FindAllStringSubmatch(text, -1) {
				if !bytes.Contains(raw, []byte(match[1])) && !slices.Contains(moved.all, match[1]) {
					moved.all = append(moved.all, match[1])
				}
			}
		}
		items[i].it.MCP = &copied
	}
	slices.Sort(moved.all)
	slices.Sort(moved.headers)
	return movedSecrets{all: slices.Compact(moved.all), headers: slices.Compact(moved.headers)}, nil
}

func toEnvRefs(values map[string]library.Value, server string, namer *variableNamer, moved []string) (map[string]library.Value, []string) {
	if len(values) == 0 {
		return values, moved
	}
	out := maps.Clone(values)
	for _, field := range slices.Sorted(maps.Keys(values)) {
		if strings.HasPrefix(values[field].Ref, needsSetupRef) {
			variable := namer.name(server, field)
			out[field] = library.Value{Ref: envRef + variable}
			moved = append(moved, variable)
		}
	}
	return out, moved
}

func envVariable(name string) string {
	return strings.ToUpper(strings.Trim(nonEnvChars.ReplaceAllString(name, "_"), "_"))
}
