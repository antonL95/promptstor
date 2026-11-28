package doctor

import (
	"fmt"
	"path/filepath"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
)

const (
	agentsFile         = "AGENTS.md"
	questionSingleTool = "Rule %q is only in %s. Where should it go?"
	answerShareAll     = "share with all selected tools"
	answerKeepOnly     = "keep only in %s"
	answerSkip         = "skip"
)

const (
	placeShare = iota
	placeKeep
	placeSkip
)

func (d *doctor) onlyIn(s scopeImports, it library.Item, tool string, selected []string) bool {
	if it.Kind != library.KindRule {
		return false
	}
	others := 0
	for _, other := range selected {
		if other == tool || !d.supports(other, library.KindRule) {
			continue
		}
		others++
		if d.readsProjectAgentsMD(other, s.target) && it.Source == filepath.Join(s.target.ProjectRoot, agentsFile) {
			return false
		}
		for _, held := range s.byTool[other].Items {
			if held.Kind == library.KindRule && !titleOnlyRule(held) && sameRule(held, it) {
				return false
			}
		}
	}
	return others > 0
}

func (d *doctor) readsProjectAgentsMD(tool string, t adapter.Target) bool {
	a, found := d.adapter(tool)
	return found && t.Scope == adapter.ScopeProject && t.ProjectRoot != "" && a.Capabilities().ReadsProjectAgentsMD
}

func sameRule(a, b library.Item) bool {
	return normalName(a.Name) == normalName(b.Name) || ruleText(a) == ruleText(b)
}

func (d *doctor) placeRule(it *library.Item, tool string) (bool, error) {
	options := []string{answerShareAll, fmt.Sprintf(answerKeepOnly, tool), answerSkip}
	at, err := d.p.Select(fmt.Sprintf(questionSingleTool, it.Name, tool), options, placeKeep)
	if err != nil {
		return false, err
	}
	switch at {
	case placeShare:
		return true, nil
	case placeKeep:
		it.Targets = library.Targets{Include: []string{tool}}
		return true, nil
	default:
		return false, nil
	}
}
