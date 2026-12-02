package doctor

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
)

const (
	rowHandEdit        = "%s edited by hand in %s"
	rowAck             = "%s: new %s, %s needs your OK"
	rowGrant           = "%s: runtime grant in %s"
	rowOwnedCopy       = "%s: PromptStor's copy overrides another version in %s"
	rowAdoptedCopy     = "%s: your copy overrides another version in %s"
	rowUnenforced      = "%s cannot enforce %s: %s (%s: %s)"
	oneDeny            = "this deny"
	severalDenies      = "these denies"
	rowLeftBehind      = "%s: %s"
	rowConflict        = "%s in %s: %s"
	rowFileConflict    = "%s (%s): %s; exclude the item for one of those agents"
	rowChoiceSuffix    = "  chosen: %s"
	rowBlockedByChoice = "%s blocked by an open decision"
	rowOutOfDate       = "%s out of date"
)

func asksDecision(f drift.Finding, kept policy.KeptCopies) bool {
	switch f.Kind {
	case drift.KindHandEdit, drift.KindRuntimeGrant, drift.KindAckRequired:
		return true
	case drift.KindSharedConflict, drift.KindInfo:
		return asksAboutCopy(f, kept)
	default:
		return false
	}
}

func (s driftSource) decisionText(f drift.Finding) string {
	subject, agents := s.subject(f), toolNames(f.Tool)
	switch f.Kind {
	case drift.KindHandEdit:
		return fmt.Sprintf(rowHandEdit, s.editedSubject(f), agents)
	case drift.KindAckRequired:
		return fmt.Sprintf(rowAck, subject, s.kindLabel(f.Item), agents)
	case drift.KindRuntimeGrant:
		return fmt.Sprintf(rowGrant, subject, agents)
	}
	if adapter.AdoptedCopy(f.Detail) {
		return fmt.Sprintf(rowAdoptedCopy, subject, agents)
	}
	return fmt.Sprintf(rowOwnedCopy, subject, agents)
}

func (s driftSource) byHandText(f drift.Finding) string {
	switch {
	case f.Kind == drift.KindUnenforcedDeny:
		names, noun := s.denyNames(f), oneDeny
		if len(names) > 1 {
			noun = severalDenies
		}
		return fmt.Sprintf(rowUnenforced, toolNames(f.Tool), noun, strings.Join(names, ", "), s.path(f.Path), f.Detail)
	case f.Kind == drift.KindLeftBehind:
		return fmt.Sprintf(rowLeftBehind, s.path(f.Path), f.Detail)
	case f.Kind == drift.KindSharedConflict && f.Path != "":
		return fmt.Sprintf(rowFileConflict, strings.Join(s.conflictNames(f), ", "), s.path(f.Path), f.Detail)
	}
	return fmt.Sprintf(rowConflict, s.subject(f), toolNames(f.Tool), f.Detail)
}

func (s driftSource) denyNames(f drift.Finding) []string {
	var denies, protective []string
	for _, id := range s.blockedItems(f.Path) {
		it, found := s.items[id]
		switch {
		case !found:
		case isDeny(it):
			denies = append(denies, it.Name)
		case it.Kind == library.KindPermission || library.IsEditGuard(it):
			protective = append(protective, it.Name)
		}
	}
	names := denies
	if len(names) == 0 {
		names = protective
	}
	if len(names) == 0 {
		return []string{s.subject(f)}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (s driftSource) conflictNames(f drift.Finding) []string {
	var names []string
	for _, id := range s.blockedItems(f.Path) {
		if it, found := s.items[id]; found {
			names = append(names, it.Name)
		}
	}
	if len(names) == 0 {
		return []string{s.subject(f)}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func filesToWrite(changes []plan.FileChange) int {
	n := 0
	for _, c := range changes {
		if rewrites(c) {
			n++
		}
	}
	return n
}

func rewrites(c plan.FileChange) bool { return c.Blocked == "" && c.Op != plan.OpNoop }

func changedTools(c plan.FileChange) []string {
	var tools []string
	for _, u := range c.Units {
		tools = append(tools, strings.Split(u.Tool, ",")...)
	}
	for _, e := range c.Removed {
		tools = append(tools, e.Tools()...)
	}
	return slices.DeleteFunc(tools, func(tool string) bool { return tool == "" })
}

func (s driftSource) syncText(outOfDate []drift.Finding) string {
	if len(outOfDate) == 0 && len(s.choices) == 0 {
		return ""
	}
	stale := map[string][]string{}
	for _, f := range outOfDate {
		stale[f.Path] = append(stale[f.Path], strings.Split(f.Tool, ",")...)
	}
	written, blocked := filesToWrite(s.changes), 0
	agents := map[string]bool{}
	for _, c := range s.changes {
		switch {
		case rewrites(c):
			tools := stale[c.Path]
			if len(tools) == 0 {
				tools = changedTools(c)
			}
			for _, tool := range tools {
				agents[agentName(tool)] = true
			}
		case strings.HasPrefix(c.Blocked, plan.ReasonEditedByHand):
			blocked++
		}
	}
	var parts []string
	if written > 0 {
		parts = append(parts, fmt.Sprintf(rowOutOfDate, counted(written, "file")))
		if len(agents) > 0 {
			parts = append(parts, strings.Join(slices.Sorted(maps.Keys(agents)), ", "))
		}
	}
	if blocked > 0 {
		parts = append(parts, fmt.Sprintf(rowBlockedByChoice, counted(blocked, "file")))
	}
	return strings.Join(parts, " · ")
}
