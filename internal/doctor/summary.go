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
	summaryTitle     = "Here is what PromptStor will do:"
	optionApply      = "Apply"
	optionChange     = "Change what is shared"
	optionReview     = "Review the %d %s"
	optionCancel     = "Cancel"
	summaryColumn    = 27
	keptNamesMax     = 3
	summaryNotesMax  = 6
	summaryNoteWidth = fallbackCols - 3
	alsoSetUp        = "Also: edit guards on, PromptStor MCP server added to every agent."
	alsoBackedUp     = "Everything is backed up first. Undo with one command."
	MoreNotesFormat  = "and %d more, see promptstor status"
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

func (k *kindCount) labels() []string {
	labels := slices.Clone(k.kinds)
	slices.SortStableFunc(labels, func(a, b string) int { return kindRank(a) - kindRank(b) })
	return labels
}

func (k *kindCount) String() string {
	labels := k.labels()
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

type summaryCounts struct{ shared, kept, different kindCount }

func countSummary(c *firstRunChoices) summaryCounts {
	var n summaryCounts
	for _, ch := range c.items {
		switch {
		case ch.group == GroupKept:
			n.kept.add(itemLabel(ch))
		case len(ch.reach) == 0:
		default:
			n.shared.add(itemLabel(ch))
		}
	}
	for _, ch := range differences(c) {
		n.different.add(itemLabel(ch))
	}
	return n
}

func renderSummary(c *firstRunChoices) string {
	v := summaryView(c)
	var out strings.Builder
	out.WriteString(summaryTitle + "\n\n")
	if v.Only != "" {
		fmt.Fprintf(&out, "  %s\n", v.Only)
	}
	for _, line := range flowLines(v) {
		fmt.Fprintln(&out, line)
	}
	for _, row := range plainRows(c, v) {
		fmt.Fprintf(&out, "  %-*s%s\n", summaryColumn, groupLabels[row.Group], row.Value)
	}
	for _, block := range [][]string{v.Notes, v.Also} {
		if len(block) == 0 {
			continue
		}
		out.WriteString("\n")
		writeIndented(&out, block)
	}
	return out.String()
}

func writeIndented(out *strings.Builder, lines []string) {
	for _, line := range lines {
		fmt.Fprintf(out, "  %s\n", line)
	}
}

func flowLines(v SummaryView) []string {
	if v.Lead == "" {
		return nil
	}
	lines := append(noteLines(v.Lead), "")
	for _, gains := range v.Gains {
		lines = append(lines, noteLines(gains)...)
	}
	for at, line := range lines {
		if line != "" {
			lines[at] = "  " + line
		}
	}
	return append(lines, "")
}

func plainRows(c *firstRunChoices, v SummaryView) []SummaryRow {
	kept := countSummary(c).kept
	if len(v.Grid.Kinds) == 0 || kept.total() == 0 {
		return v.Rows
	}
	return append([]SummaryRow{{Group: GroupKept, Value: kept.String()}}, v.Rows...)
}

func orNothing(s string) string {
	if s == "" {
		return "nothing"
	}
	return s
}

func differenceWinners(c *firstRunChoices) []string {
	var winners []string
	for _, ch := range differences(c) {
		winners = append(winners, ch.winner)
	}
	return union(nil, winners)
}

func winnerPhrase(c *firstRunChoices) string {
	if winners := differenceWinners(c); len(winners) == 1 {
		return agentName(winners[0]) + "'s version"
	}
	return "the chosen version"
}

func summaryNotes(c *firstRunChoices) ([]string, map[string]bool) {
	var others []string
	if n := len(c.notPulled); n > 0 {
		names := c.notPulled[:min(n, keptNamesMax)]
		if n > keptNamesMax {
			names = append(slices.Clone(names), fmt.Sprintf("%d more", n-keptNamesMax))
		}
		others = append(others, noteLines("Not pulled into the library: "+joinNames(names)+".")...)
	}
	if line := changedFiles(c); line != "" {
		others = append(others, noteLines(line)...)
	}
	notes := agentNotes(c)
	agents := make([][]string, len(notes))
	total := 0
	for at, note := range notes {
		agents[at] = noteLines(note.text)
		total += len(agents[at])
	}
	n := len(agents)
	budget := summaryNotesMax - len(others)
	if total > budget {
		n = 0
		for used := 0; n < len(agents) && used+len(agents[n]) <= budget-1; n++ {
			used += len(agents[n])
		}
	}
	named := map[string]bool{}
	for _, note := range notes[:n] {
		named[note.tool] = true
	}
	shown := slices.Concat(agents[:n]...)
	if n < len(agents) {
		shown = append(shown, fmt.Sprintf(MoreNotesFormat, len(agents)-n))
	}
	return slices.Concat(shown, others), named
}

type agentNote struct{ tool, text string }

func noteLines(note string) []string {
	lines := wrap(note, summaryNoteWidth)
	for at := 1; at < len(lines); at++ {
		lines[at] = "  " + lines[at]
	}
	return lines
}

type agentFacts struct {
	unsupported, partly kindCount
	kept                []string
}

func agentNotes(c *firstRunChoices) []agentNote {
	byTool := map[string]*agentFacts{}
	facts := func(tool string) *agentFacts {
		if byTool[tool] == nil {
			byTool[tool] = &agentFacts{}
		}
		return byTool[tool]
	}
	for _, ch := range c.items {
		if ch.shared() {
			for _, tool := range ch.unsupported {
				facts(tool).unsupported.add(itemLabel(ch))
			}
			for _, tool := range ch.partly {
				facts(tool).partly.add(itemLabel(ch))
			}
		}
		for _, tool := range keepingOwn(ch) {
			facts(tool).kept = append(facts(tool).kept, ch.cand.it.Name)
		}
	}
	var notes []agentNote
	for _, tool := range slices.Sorted(maps.Keys(byTool)) {
		f := byTool[tool]
		parts := slices.Concat(
			kindFacts(&f.unsupported, "cannot enforce %s", "cannot use %s"),
			kindFacts(&f.partly, "enforces %s only partly", "takes %s only partly"),
		)
		if len(f.kept) > 0 {
			kept := slices.Compact(slices.Sorted(slices.Values(f.kept)))
			what := "copy of " + counted(len(kept), "item")
			if len(kept) <= keptNamesMax {
				what = joinNames(kept)
			}
			parts = append(parts, "keeps its own "+what)
		}
		notes = append(notes, agentNote{tool: tool, text: agentName(tool) + ": " + strings.Join(parts, ", ") + "."})
	}
	return notes
}

func keepingOwn(ch *choice) []string {
	var tools []string
	for _, tool := range slices.Sorted(maps.Keys(ch.kept)) {
		if ch.kept[tool] != keptLinked {
			tools = append(tools, tool)
		}
	}
	return tools
}

func kindFacts(k *kindCount, denyFormat, otherFormat string) []string {
	var parts []string
	if n := k.counts["deny"]; n > 0 {
		parts = append(parts, fmt.Sprintf(denyFormat, counted(n, "deny")))
	}
	rest := kindCount{}
	for _, label := range k.kinds {
		if label == "deny" {
			continue
		}
		for range k.counts[label] {
			rest.add(label)
		}
	}
	if rest.total() > 0 {
		parts = append(parts, fmt.Sprintf(otherFormat, rest.String()))
	}
	return parts
}

func joinNames(names []string) string {
	if len(names) <= 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func (c *firstRunChoices) replacedFiles() []string {
	var replaced []string
	for _, ch := range c.items {
		if ch.group != GroupDifferent {
			continue
		}
		for _, entry := range ch.replaces {
			replaced = append(replaced, entry.Path)
		}
	}
	return union(nil, replaced)
}

func changedFiles(c *firstRunChoices) string {
	var parts []string
	if n := len(c.replacedFiles()); n > 0 {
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
		if ch.group == GroupDifferent && len(ch.reach) > 0 && len(c.tools) > 1 {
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
		at, err := d.askSummary(s.choices, opts)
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

func (d *doctor) askSummary(c *firstRunChoices, opts []string) (int, error) {
	if p, found := d.presenter(); found {
		return p.Summary(summaryView(c), opts, 0)
	}
	return d.p.Select(renderSummary(c), opts, 0)
}

func (d *doctor) resettle(s *firstRunState) error {
	shown := d.w
	d.w = &writer{w: io.Discard}
	defer func() { d.w = shown }()
	return d.settle(s)
}
