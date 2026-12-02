package doctor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/plan"
)

const (
	statusReplaced    = "replaced on the first run: %s (the original is in snapshot %s)"
	statusKeepsOwn    = "%s: keeps its own %s"
	statusUnsupported = "%s: %s: %s"
	statusBlocked     = "%s is blocked (%s)"
	removedReplaced   = "%s was replaced on the first run; the original is in snapshot %s"
)

func Status(e engine.Engine, project string) ([]string, error) {
	home := e.Env.Home
	merged, _, err := e.Library(project)
	if err != nil {
		return nil, err
	}
	p, err := e.Plan(project, plan.Options{})
	if err != nil {
		return nil, err
	}
	var facts []string
	for _, it := range merged.Items {
		for _, tool := range it.Targets.Exclude {
			if slices.Contains(e.Config.Tools, tool) {
				facts = append(facts, fmt.Sprintf(statusKeepsOwn, agentName(tool), it.Name))
			}
		}
	}
	for _, u := range p.Unsupported {
		if !adapter.Provided(u) {
			facts = append(facts, fmt.Sprintf(statusUnsupported, agentName(u.Tool), u.Name, displayText(home, u.Reason)))
		}
	}
	slices.Sort(facts)
	var lines []string
	for _, c := range p.Changes {
		if c.Blocked != "" && !strings.HasPrefix(c.Blocked, plan.ReasonSymlinked) && !strings.HasPrefix(c.Blocked, plan.ReasonExternal) {
			lines = append(lines, fmt.Sprintf(statusBlocked, displayPath(home, c.Path), displayText(home, c.Blocked)))
		}
	}
	slices.Sort(lines)
	lines = append(lines, slices.Compact(facts)...)
	for _, path := range e.Config.Replaced {
		lines = append(lines, fmt.Sprintf(statusReplaced, displayPath(home, path), e.Config.FirstRunSnapshot))
	}
	return lines, nil
}

func ReplacedOriginals(e engine.Engine, p engine.Plan) []string {
	var notes []string
	for _, c := range p.Changes {
		if c.Blocked != "" || !slices.Contains(e.Config.Replaced, c.Path) || (c.Op != plan.OpDelete && len(c.Removed) == 0) {
			continue
		}
		notes = append(notes, fmt.Sprintf(removedReplaced, displayPath(e.Env.Home, c.Path), e.Config.FirstRunSnapshot))
	}
	return notes
}
