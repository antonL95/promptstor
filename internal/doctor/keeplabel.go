package doctor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
)

const (
	keepOneAgent   = "Keep my edit, only %s gets it"
	keepSomeAgents = "Keep my edit, %s get it"
	keepDiffering  = "Keep my edit, the library takes it"
	keepRefused    = "Keep my edit (not possible here: move the secret to an env variable first)"
	keepUnreadable = "Keep my edit (not possible here: it cannot be read back into the library)"
)

func (d *doctor) keepLabel(f drift.Finding) string {
	items, err := d.pullUnit(f)
	if err != nil || len(items) == 0 {
		return keepUnreadable
	}
	secret := slices.ContainsFunc(items, func(si stagedItem) bool { return holdsSecret(si.it) })
	if secret && slices.ContainsFunc(items, func(si stagedItem) bool { return si.it.Layer == library.LayerProject }) {
		return keepRefused
	}
	edited := strings.Split(f.Tool, ",")
	var first []string
	everyone, alike := true, true
	for at, si := range items {
		it := si.it
		if holdsSecret(it) {
			it.Targets = library.Targets{Include: slices.Clone(edited)}
		}
		receivers := sortedTools(append(d.receivers(it, nil), edited...))
		all := sortedTools(append(d.receivers(library.Item{Kind: it.Kind}, nil), edited...))
		everyone = everyone && slices.Equal(receivers, all)
		if at == 0 {
			first = receivers
		}
		alike = alike && slices.Equal(receivers, first)
	}
	switch {
	case everyone:
		return handPull
	case !alike:
		return keepDiffering
	case len(first) == 1:
		return fmt.Sprintf(keepOneAgent, agentName(first[0]))
	}
	return fmt.Sprintf(keepSomeAgents, joinedNames(first))
}

func sortedTools(tools []string) []string {
	slices.Sort(tools)
	return slices.Compact(tools)
}

func joinedNames(tools []string) string {
	names := make([]string, len(tools))
	for at, tool := range tools {
		names[at] = agentName(tool)
	}
	slices.Sort(names)
	last := len(names) - 1
	if last == 0 {
		return names[0]
	}
	return strings.Join(names[:last], ", ") + " and " + names[last]
}
