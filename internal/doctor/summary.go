package doctor

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
)

const (
	summaryTitle  = "Here is what PromptStor will do:"
	optionApply   = "Apply"
	optionChange  = "Change what is shared"
	optionReview  = "Review the %d %s"
	optionCancel  = "Cancel"
	summaryColumn = 27
	keptNamesMax  = 3
	summaryAlso   = "  Also: edit guards on, PromptStor MCP server added to every agent.\n  Everything is backed up first. Undo with one command.\n"
)

var groupLabels = map[Group]string{
	GroupShared:    "Share with every agent",
	GroupKept:      "Keep with their agent",
	GroupDifferent: "Different between agents",
	GroupLeftAlone: "Left alone",
}

var agentNames = map[string]string{
	adapter.ClaudeCode:  "Claude Code",
	adapter.Codex:       "Codex",
	adapter.GeminiCLI:   "Gemini CLI",
	adapter.OpenCode:    "opencode",
	adapter.Antigravity: "Antigravity",
	adapter.Cursor:      "Cursor",
}

func agentName(tool string) string {
	if name, found := agentNames[tool]; found {
		return name
	}
	return tool
}

type kindCount struct {
	kinds  []string
	counts map[string]int
}

func (k *kindCount) add(label string) {
	if k.counts == nil {
		k.counts = map[string]int{}
	}
	if k.counts[label] == 0 {
		k.kinds = append(k.kinds, label)
	}
	k.counts[label]++
}

func (k *kindCount) total() int {
	total := 0
	for _, n := range k.counts {
		total += n
	}
	return total
}

func (k *kindCount) String() string {
	labels := slices.Clone(k.kinds)
	slices.SortStableFunc(labels, func(a, b string) int { return kindRank(a) - kindRank(b) })
	parts := make([]string, len(labels))
	for i, label := range labels {
		parts[i] = counted(k.counts[label], label)
	}
	return strings.Join(parts, ", ")
}

var kindOrder = []string{"rule", "skill", "command", "subagent", "deny", "permission", "MCP server", "hook"}

func kindRank(label string) int {
	if at := slices.Index(kindOrder, label); at >= 0 {
		return at
	}
	return len(kindOrder)
}

func counted(n int, label string) string {
	switch {
	case n == 1:
		return fmt.Sprintf("1 %s", label)
	case label == "deny":
		return fmt.Sprintf("%d denies", n)
	}
	return fmt.Sprintf("%d %ss", n, label)
}

func itemLabel(ch *choice) string {
	if isDeny(ch.cand.it) {
		return "deny"
	}
	return kindLabel(ch.cand.it.Kind)
}

func isDeny(it library.Item) bool {
	p := it.Portable
	return it.Kind == library.KindPermission && p != nil && len(p.AllowMCPServers) == 0 && (len(p.DenyCommands) > 0 || len(p.DenyPaths) > 0)
}

func sharedDeny(ch *choice) bool {
	return ch.shared() && isDeny(ch.cand.it)
}

func renderSummary(c *firstRunChoices) string {
	var shared, kept, different kindCount
	for _, ch := range c.items {
		switch {
		case ch.group == GroupKept:
			kept.add(itemLabel(ch))
		case len(ch.reach) == 0:
		case ch.group == GroupDifferent:
			shared.add(itemLabel(ch))
			different.add(itemLabel(ch))
		default:
			shared.add(itemLabel(ch))
		}
	}
	var out strings.Builder
	out.WriteString(summaryTitle + "\n\n")
	row := func(g Group, value string) {
		fmt.Fprintf(&out, "  %-*s%s\n", summaryColumn, groupLabels[g], value)
	}
	if len(c.tools) == 1 {
		fmt.Fprintf(&out, "  Only %s was found, so nothing is shared yet.\n", agentName(c.tools[0]))
	} else {
		row(GroupShared, orNothing(shared.String()))
	}
	if kept.total() > 0 {
		row(GroupKept, kept.String())
	}
	if n := different.total(); n > 0 && len(c.tools) > 1 {
		row(GroupDifferent, fmt.Sprintf("%s, %s replaces the others", counted(n, "item"), winnerPhrase(c)))
	}
	if c.leftAlone > 0 {
		row(GroupLeftAlone, counted(c.leftAlone, "item")+" in files managed elsewhere (symlinks)")
	}
	if notes := summaryNotes(c); len(notes) > 0 {
		out.WriteString("\n")
		for _, note := range notes {
			fmt.Fprintf(&out, "  %s\n", note)
		}
	}
	out.WriteString("\n" + summaryAlso)
	return out.String()
}

func orNothing(s string) string {
	if s == "" {
		return "nothing"
	}
	return s
}

func winnerPhrase(c *firstRunChoices) string {
	winners := map[string]bool{}
	for _, ch := range c.items {
		if ch.group == GroupDifferent {
			winners[ch.winner] = true
		}
	}
	if len(winners) == 1 {
		return agentName(slices.Collect(maps.Keys(winners))[0]) + "'s version"
	}
	return "the chosen version"
}

func summaryNotes(c *firstRunChoices) []string {
	var notes []string
	notes = append(notes, agentNotes(c, func(ch *choice) []string { return ch.unsupported }, "%s cannot enforce %s", "%s cannot use %s")...)
	notes = append(notes, agentNotes(c, func(ch *choice) []string { return ch.partly }, "%s enforces %s only partly", "%s takes %s only partly")...)
	notes = append(notes, keptNotes(c)...)
	if line := changedFiles(c); line != "" {
		notes = append(notes, line)
	}
	return notes
}

func agentNotes(c *firstRunChoices, tools func(*choice) []string, denyFormat, otherFormat string) []string {
	byTool := map[string]*kindCount{}
	for _, ch := range c.items {
		if !ch.shared() {
			continue
		}
		for _, tool := range tools(ch) {
			if byTool[tool] == nil {
				byTool[tool] = &kindCount{}
			}
			byTool[tool].add(itemLabel(ch))
		}
	}
	var notes []string
	for _, tool := range slices.Sorted(maps.Keys(byTool)) {
		k := byTool[tool]
		if n := k.counts["deny"]; n > 0 {
			notes = append(notes, fmt.Sprintf(denyFormat, agentName(tool), counted(n, "deny"))+".")
			delete(k.counts, "deny")
			k.kinds = slices.DeleteFunc(k.kinds, func(label string) bool { return label == "deny" })
		}
		if k.total() > 0 {
			notes = append(notes, fmt.Sprintf(otherFormat, agentName(tool), k.String())+".")
		}
	}
	return notes
}

func keptNotes(c *firstRunChoices) []string {
	names := map[string][]string{}
	for _, ch := range c.items {
		for tool := range ch.kept {
			names[tool] = append(names[tool], ch.cand.it.Name)
		}
	}
	var notes []string
	for _, tool := range slices.Sorted(maps.Keys(names)) {
		kept := slices.Compact(slices.Sorted(slices.Values(names[tool])))
		what := "copy of " + counted(len(kept), "item")
		if len(kept) <= keptNamesMax {
			what = joinNames(kept)
		}
		notes = append(notes, fmt.Sprintf("%s keeps its own %s.", agentName(tool), what))
	}
	return notes
}

func joinNames(names []string) string {
	if len(names) <= 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func changedFiles(c *firstRunChoices) string {
	replaced := map[string]bool{}
	for _, ch := range c.items {
		if ch.group != GroupDifferent {
			continue
		}
		for _, entry := range ch.replaces {
			replaced[entry.Path] = true
		}
	}
	var parts []string
	if n := len(replaced); n > 0 {
		parts = append(parts, counted(n, "file")+" replaced")
	}
	if c.moved > 0 {
		parts = append(parts, counted(c.moved, "rule")+" moved into the managed section")
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ", ") + "."
}

func differences(c *firstRunChoices) []*choice {
	var out []*choice
	for _, ch := range c.items {
		if ch.group == GroupDifferent && len(c.tools) > 1 {
			out = append(out, ch)
		}
	}
	return out
}

func summaryOptions(c *firstRunChoices) []string {
	opts := []string{optionApply, optionChange}
	if n := len(differences(c)); n > 0 {
		noun := "differences"
		if n == 1 {
			noun = "difference"
		}
		opts = append(opts, fmt.Sprintf(optionReview, n, noun))
	}
	return append(opts, optionCancel)
}

type inputDiscarder interface {
	DiscardInput() error
}

func (d *doctor) summaryLoop(s *firstRunState) (bool, error) {
	for {
		if p, ok := d.p.(inputDiscarder); ok {
			if err := p.DiscardInput(); err != nil {
				return false, err
			}
		}
		opts := summaryOptions(s.choices)
		at, err := d.p.Select(renderSummary(s.choices), opts, 0)
		if err != nil {
			return false, err
		}
		switch opts[at] {
		case optionApply:
			return true, nil
		case optionChange:
			err = d.change(s)
		case optionCancel:
			return false, nil
		default:
			err = d.reviewDifferences(s)
		}
		if err != nil {
			return false, err
		}
	}
}

func (d *doctor) resettle(s *firstRunState) error {
	shown := d.w
	d.w = &writer{w: io.Discard}
	defer func() { d.w = shown }()
	return d.settle(s)
}
