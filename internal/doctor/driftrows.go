package doctor

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
)

const (
	rowHandEdit        = "%s edited by hand in %s"
	rowAck             = "%s: new %s, %s needs your OK"
	rowGrant           = "%s: runtime grant in %s"
	rowOwnedCopy       = "%s: PromptStor's copy overrides another version in %s"
	rowAdoptedCopy     = "%s: your copy overrides another version in %s"
	rowUnenforced      = "%s cannot enforce this deny: %s (%s: %s)"
	rowLeftBehind      = "%s: %s"
	rowConflict        = "%s in %s: %s"
	rowFileConflict    = "%s (%s): %s; exclude the item for one of those agents"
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
		return fmt.Sprintf(rowUnenforced, toolNames(f.Tool), s.subject(f), s.path(f.Path), f.Detail)
	case f.Kind == drift.KindLeftBehind:
		return fmt.Sprintf(rowLeftBehind, s.path(f.Path), f.Detail)
	case f.Path != "":
		return fmt.Sprintf(rowFileConflict, s.subject(f), s.path(f.Path), f.Detail)
	}
	return fmt.Sprintf(rowConflict, s.subject(f), toolNames(f.Tool), f.Detail)
}

func (s driftSource) syncText(outOfDate []drift.Finding) string {
	if len(outOfDate) == 0 {
		return ""
	}
	stale := map[string][]string{}
	for _, f := range outOfDate {
		stale[f.Path] = append(stale[f.Path], strings.Split(f.Tool, ",")...)
	}
	written, blocked := 0, 0
	agents := map[string]bool{}
	for _, c := range s.changes {
		switch {
		case c.Blocked == "" && c.Op != plan.OpNoop:
			written++
			for _, tool := range stale[c.Path] {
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
