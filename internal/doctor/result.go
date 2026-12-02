package doctor

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

const (
	resultUndo         = "Undo everything: " + RestoreCommand + "%s\n"
	resultDetails      = "Details: promptstor status\n"
	resultNeeds        = "Needs you, run promptstor doctor:\n"
	resultNothing      = "%s gets nothing shared"
	resultSharedOnly   = "Done. PromptStor shared %s."
	resultSideFile     = "%s gets the shared rules from %s, because %s %s."
	stateLinkedFile    = "is a symlink"
	stateLinkedDir     = "is in a symlinked folder"
	stateManagedOut    = "is managed externally"
	reasonAcknowledged = "acknowledged: "
	resultTryPrefix    = "Try it: "
	resultTryRule      = resultTryPrefix + "ask %s about your \"%s\" rules"
	resultTrySkill     = resultTryPrefix + "ask %s to use the %s skill"
	resultTryCmd       = resultTryPrefix + "run /%s in %s"
	resultOnlyAgent    = "Done. Only %s was found, so nothing is shared yet. %s now in the library."
)

type delivery struct {
	id   library.ID
	tool string
}

type deliveries struct{ written, mentioned, failed map[delivery]bool }

func received(synced engine.Plan) deliveries {
	got := deliveries{written: map[delivery]bool{}, mentioned: map[delivery]bool{}, failed: map[delivery]bool{}}
	for _, c := range synced.Changes {
		for _, u := range slices.Concat(c.Units, c.Adopted, c.Record) {
			for tool := range strings.SplitSeq(u.Tool, ",") {
				for _, id := range u.Items {
					got.mentioned[delivery{id, tool}] = true
					if c.Blocked == "" {
						got.written[delivery{id, tool}] = true
					}
				}
			}
		}
	}
	for _, u := range synced.Unsupported {
		at := delivery{u.ItemID, u.Tool}
		if adapter.Provided(u) {
			got.written[at] = true
			continue
		}
		got.failed[at] = true
	}
	return got
}

func (got deliveries) reached(ch *choice, tool string) bool {
	at := delivery{ch.cand.it.ID, tool}
	if got.written[at] {
		return true
	}
	return slices.Contains(ch.reach, tool) && !got.mentioned[at] && !got.failed[at]
}

type sharedResult struct {
	kinds   kindCount
	agents  map[string]bool
	got     map[string]*kindCount
	counted []*choice
}

func shareResult(c *firstRunChoices, got deliveries) sharedResult {
	r := sharedResult{agents: map[string]bool{}, got: map[string]*kindCount{}}
	need := min(2, len(c.tools))
	for _, ch := range c.items {
		if !ch.shared() || !ch.cand.kept() || !ch.cand.stored {
			continue
		}
		reached := reachedTools(c, got, ch)
		if len(reached) < need || need == 0 {
			continue
		}
		r.kinds.add(itemLabel(ch))
		r.counted = append(r.counted, ch)
		for _, tool := range reached {
			r.agents[tool] = true
			if r.got[tool] == nil {
				r.got[tool] = &kindCount{}
			}
			r.got[tool].add(itemLabel(ch))
		}
	}
	return r
}

func reachedTools(c *firstRunChoices, got deliveries, ch *choice) []string {
	return slices.DeleteFunc(slices.Clone(c.tools), func(tool string) bool { return !got.reached(ch, tool) })
}

func renderResult(c *firstRunChoices, synced engine.Plan, snapshot string) string {
	got := received(synced)
	r := shareResult(c, got)
	var out strings.Builder
	writeLines := func(lines []string) {
		for _, line := range lines {
			out.WriteString(line)
			out.WriteByte('\n')
		}
	}
	writeLines(wrap(doneText(c, r), fallbackCols))
	if lines := slices.Concat(r.missing(c, synced, got), sideFileLines(c, synced)); len(lines) > 0 {
		out.WriteString("\n")
		for _, line := range lines {
			writeLines(hanging(line, "", "  "))
		}
	}
	out.WriteString("\n")
	if hint := r.tryIt(c, got); hint != "" {
		writeLines([]string{hint})
	}
	if snapshot != "" {
		fmt.Fprintf(&out, resultUndo, snapshot)
	}
	out.WriteString(resultDetails)
	if lines := problemLines(c, synced); len(lines) > 0 {
		out.WriteString("\n" + resultNeeds)
		for _, line := range lines {
			writeLines(hanging(line, "  ", "    "))
		}
	}
	return out.String()
}

func doneText(c *firstRunChoices, r sharedResult) string {
	if len(c.tools) == 1 {
		var stored kindCount
		for _, ch := range c.items {
			if ch.cand.kept() && ch.cand.stored {
				stored.add(itemLabel(ch))
			}
		}
		what := "Nothing is"
		if n := stored.total(); n > 0 {
			verb := " are"
			if n == 1 {
				verb = " is"
			}
			what = "Its " + joinNames(strings.Split(stored.String(), ", ")) + verb
		}
		return fmt.Sprintf(resultOnlyAgent, agentName(c.tools[0]), what)
	}
	if len(r.counted) == 0 {
		return "Done. Nothing is shared yet."
	}
	everything := joinNames(strings.Split(r.kinds.String(), ", "))
	full := r.full(c)
	if len(full) < 2 {
		return fmt.Sprintf(resultSharedOnly, everything)
	}
	names := make([]string, len(full))
	for i, tool := range full {
		names[i] = agentName(tool)
	}
	return fmt.Sprintf("Done. %s now share %s.", joinNames(names), everything)
}

func (r sharedResult) full(c *firstRunChoices) []string {
	var full []string
	for _, tool := range byPreference(c.tools) {
		if got := r.got[tool]; got != nil && got.total() == r.kinds.total() {
			full = append(full, tool)
		}
	}
	return full
}

func (r sharedResult) missing(c *firstRunChoices, synced engine.Plan, got deliveries) []string {
	if len(c.tools) < 2 || len(r.counted) == 0 {
		return nil
	}
	named := r.full(c)
	if len(named) < 2 {
		named = nil
	}
	var lines []string
	for _, tool := range byPreference(c.tools) {
		if slices.Contains(named, tool) {
			continue
		}
		reason := reasonFor(c, synced, tool, r.lost(got, tool))
		if !r.agents[tool] {
			lines = append(lines, withReason(fmt.Sprintf(resultNothing, agentName(tool)), reason))
			continue
		}
		lines = append(lines, withReason(agentName(tool)+" gets "+r.partOf(r.got[tool]), reason))
	}
	return lines
}

func (r sharedResult) lost(got deliveries, tool string) []library.ID {
	var lost []library.ID
	for _, ch := range r.counted {
		if !got.reached(ch, tool) {
			lost = append(lost, ch.cand.it.ID)
		}
	}
	return lost
}

func (r sharedResult) partOf(got *kindCount) string {
	var have, without []string
	for _, label := range r.kinds.labels() {
		n, total := got.counts[label], r.kinds.counts[label]
		switch {
		case n == 0:
			without = append(without, strings.TrimPrefix(counted(2, label), "2 "))
		case n < total:
			have = append(have, fmt.Sprintf("%d of %s", n, counted(total, label)))
		default:
			have = append(have, counted(n, label))
		}
	}
	text := joinNames(have)
	if len(without) > 0 {
		text += ", not the " + joinNames(without)
	}
	return text
}

func withReason(line, reason string) string {
	if reason == "" {
		return line + "."
	}
	return line + ": " + strings.TrimSuffix(reason, ".") + "."
}

func reasonFor(c *firstRunChoices, synced engine.Plan, tool string, ids []library.ID) string {
	for _, u := range sortedUnsupported(synced.Unsupported) {
		if u.Tool == tool && !adapter.Provided(u) && slices.Contains(ids, u.ItemID) {
			return displayText(c.home, strings.TrimPrefix(u.Reason, reasonAcknowledged))
		}
	}
	return ""
}

type sideFile struct{ tool, path, standsIn string }

func sideFiles(synced engine.Plan) []sideFile {
	var sides []sideFile
	for _, change := range synced.Changes {
		if change.Blocked != "" {
			continue
		}
		for _, u := range change.Units {
			if u.StandsIn == "" || u.Kind != manifest.UnitFile {
				continue
			}
			for tool := range strings.SplitSeq(u.Tool, ",") {
				sides = append(sides, sideFile{tool, u.Path, u.StandsIn})
			}
		}
	}
	return sides
}

func sideFileLines(c *firstRunChoices, synced engine.Plan) []string {
	var lines []string
	for _, side := range sideFiles(synced) {
		lines = append(lines, fmt.Sprintf(resultSideFile, agentName(side.tool), displayPath(c.home, side.path), displayPath(c.home, side.standsIn), elsewhereState(c.home, side.standsIn)))
	}
	slices.Sort(lines)
	return slices.Compact(lines)
}

func elsewhereState(home, path string) string {
	link, linked, err := fsx.LinkedAncestor(home, path)
	switch {
	case err != nil || !linked:
		return stateManagedOut
	case link == path:
		return stateLinkedFile
	}
	return stateLinkedDir
}

func hanging(text, first, rest string) []string {
	lines := wrap(text, fallbackCols-len(rest))
	for at := range lines {
		if at == 0 {
			lines[at] = first + lines[at]
			continue
		}
		lines[at] = rest + lines[at]
	}
	return lines
}

func (r sharedResult) tryIt(c *firstRunChoices, got deliveries) string {
	hints := slices.DeleteFunc(slices.Clone(r.counted), func(ch *choice) bool { return tryText(ch, "") == "" })
	slices.SortStableFunc(hints, func(a, b *choice) int {
		return cmp.Or(kindRank(itemLabel(a))-kindRank(itemLabel(b)), boolRank(a.winner != c.primary)-boolRank(b.winner != c.primary))
	})
	for _, ch := range hints {
		for _, tool := range byPreference(c.tools) {
			if tool != ch.winner && got.written[delivery{ch.cand.it.ID, tool}] {
				return tryText(ch, agentName(tool))
			}
		}
	}
	return ""
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

func tryText(ch *choice, agent string) string {
	name := ch.cand.it.Name
	switch ch.cand.it.Kind {
	case library.KindRule:
		return fmt.Sprintf(resultTryRule, agent, name)
	case library.KindSkill:
		return fmt.Sprintf(resultTrySkill, agent, name)
	case library.KindCommand:
		return fmt.Sprintf(resultTryCmd, name, agent)
	}
	return ""
}

func problemLines(c *firstRunChoices, synced engine.Plan) []string {
	blocked := map[string]string{}
	note := func(path, reason string) {
		if strings.HasPrefix(reason, plan.ReasonSymlinked) || strings.HasPrefix(reason, plan.ReasonExternal) {
			return
		}
		if _, found := blocked[path]; !found {
			blocked[path] = reason
		}
	}
	for _, b := range c.blocked {
		note(b.path, b.reason)
	}
	for _, change := range synced.Changes {
		if change.Blocked != "" {
			note(change.Path, change.Blocked)
		}
	}
	var lines []string
	for _, path := range slices.Sorted(maps.Keys(blocked)) {
		lines = append(lines, fmt.Sprintf("%s is blocked (%s)", displayPath(c.home, path), displayText(c.home, blocked[path])))
	}
	var findings []string
	for _, f := range c.problems {
		if !f.Kind.BlocksClean() || blocked[f.Path] != "" {
			continue
		}
		findings = append(findings, findingLine(c.home, f))
	}
	slices.Sort(findings)
	return slices.Concat(lines, slices.Compact(findings))
}

func findingLine(home string, f drift.Finding) string {
	var agents []string
	for tool := range strings.SplitSeq(f.Tool, ",") {
		if tool != "" {
			agents = append(agents, agentName(tool))
		}
	}
	subject := cmp.Or(f.Name, displayPath(home, f.Path))
	if f.Name != "" && f.Path != "" {
		subject += " in " + displayPath(home, f.Path)
	}
	line := subject + ": " + displayText(home, cmp.Or(f.Detail, string(f.Kind)))
	if len(agents) > 0 {
		line = joinNames(agents) + ": " + line
	}
	return line
}
