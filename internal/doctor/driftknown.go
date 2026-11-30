package doctor

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
)

const (
	labelProject       = "Project"
	labelSeveralAgents = "Several agents"
	causeNeedsSetup    = "needs %s set"
	envSecretPrefix    = "env/"
)

type knownGroup struct {
	agent string
	mark  KnownMark
	cause string
}

type knownCount struct {
	what    kindCount
	counted map[string]bool
}

func (s driftSource) knownLines(findings []drift.Finding) []KnownLine {
	groups := map[knownGroup]*knownCount{}
	for _, f := range findings {
		group := knownGroup{agent: knownAgent(f.Tool), mark: s.knownMark(f), cause: s.shown(s.cause(f))}
		count := groups[group]
		if count == nil {
			count = &knownCount{counted: map[string]bool{}}
			groups[group] = count
		}
		ids := s.countedItems(f)
		for _, id := range ids {
			count.add(string(id), s.kindLabel(id))
		}
		if len(ids) == 0 && (group.mark == KnownCannot || group.mark == KnownPartly) {
			count.add(strings.Join([]string{f.Path, f.Name, f.Detail}, "\x00"), s.kindLabel(f.Item))
		}
	}
	var lines []KnownLine
	for group, count := range groups {
		lines = append(lines, KnownLine{Agent: group.agent, Mark: group.mark, What: count.what.String(), Cause: group.cause})
	}
	slices.SortFunc(lines, func(a, b KnownLine) int {
		return cmp.Or(cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Mark, b.Mark), cmp.Compare(a.Cause, b.Cause))
	})
	return lines
}

func (c *knownCount) add(identity, label string) {
	if !c.counted[identity] {
		c.counted[identity] = true
		c.what.add(label)
	}
}

func (s driftSource) countedItems(f drift.Finding) []library.ID {
	wholeFile := f.Kind == drift.KindSymlinked || f.Kind == drift.KindExternal || f.Kind == drift.KindUnsupported && f.Name == ""
	if wholeFile {
		if ids := s.blockedItems(f.Path); len(ids) > 0 {
			return ids
		}
	}
	if f.Item != "" {
		return []library.ID{f.Item}
	}
	return nil
}

func knownAgent(tools string) string {
	switch {
	case tools == "":
		return labelProject
	case strings.Contains(tools, ","):
		return labelSeveralAgents
	}
	return printable(agentName(tools))
}

func (s driftSource) knownMark(f drift.Finding) KnownMark {
	switch f.Kind {
	case drift.KindUnsupported:
		if f.Name != "" && s.takes(f.Tool, f.Item) {
			return KnownPartly
		}
		return KnownCannot
	case drift.KindNeedsSetup:
		return KnownCannot
	case drift.KindSymlinked, drift.KindForeign, drift.KindExternal, drift.KindIgnoredFile:
		return KnownElsewhere
	default:
		return KnownNote
	}
}

func (s driftSource) takes(tool string, id library.ID) bool {
	return id != "" && slices.ContainsFunc(s.changes, func(c plan.FileChange) bool {
		if c.Blocked != "" && !strings.HasPrefix(c.Blocked, plan.ReasonEditedByHand) {
			return false
		}
		return slices.ContainsFunc(c.Units, func(u plan.Unit) bool {
			return slices.Contains(u.Items, id) && slices.Contains(strings.Split(u.Tool, ","), tool)
		})
	})
}

func (s driftSource) cause(f drift.Finding) string {
	switch f.Kind {
	case drift.KindUnsupported:
		if f.Name == "" && f.Path != "" {
			return s.path(f.Path) + ": " + f.Detail
		}
	case drift.KindNeedsSetup:
		return needsSetupCause(f.Detail)
	case drift.KindSymlinked:
		return fmt.Sprintf(strings.TrimSuffix(noteSymlinkFormat, "\n"), s.path(f.Path))
	case drift.KindForeign:
		if pluginForeign(f.Tool, f.Name) {
			return noteAntigravity
		}
	case drift.KindUnresolvedImport:
		return fmt.Sprintf("%s: %s (%s)", s.path(f.Path), f.Detail, f.Name)
	case drift.KindOnlyIn, drift.KindLockViolation:
		return s.subject(f) + ": " + f.Detail
	case drift.KindIgnoredFile, drift.KindInfo:
		switch {
		case f.Path != "":
			return s.path(f.Path) + ": " + namingAgents(f.Detail)
		case f.Copy != "":
			return s.subject(f) + ": " + f.Detail
		}
	}
	return f.Detail
}

func namingAgents(detail string) string {
	tools, found := strings.CutPrefix(detail, drift.LoadedTwice)
	if !found {
		return detail
	}
	return drift.LoadedTwice + toolNames(strings.ReplaceAll(tools, ", ", ","))
}

func needsSetupCause(detail string) string {
	names, found := strings.CutPrefix(detail, engine.ReasonNeedsSetup)
	if !found {
		return detail
	}
	keys := strings.Split(names, ", ")
	for i, key := range keys {
		keys[i] = strings.TrimPrefix(key, envSecretPrefix)
	}
	return fmt.Sprintf(causeNeedsSetup, strings.Join(keys, ", "))
}
