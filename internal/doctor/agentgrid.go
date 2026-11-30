package doctor

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	leadFormat    = "Every agent gets everything shared. Where two disagree, %s is used."
	alreadyShared = "Every agent already has everything shared."
)

func leadLine(c *firstRunChoices) string {
	return fmt.Sprintf(leadFormat, usedVersion(c, "the version you chose"))
}

func usedVersion(c *firstRunChoices, afterReview string) string {
	if slices.ContainsFunc(differences(c), func(ch *choice) bool { return ch.reviewed }) {
		return afterReview
	}
	primary := agentName(c.primary) + "'s version"
	switch winners := differenceWinners(c); len(winners) {
	case 0:
		return primary
	case 1:
		return agentName(winners[0]) + "'s version"
	}
	return primary + " where it has one"
}

func (g AgentGrid) anyCannot() bool {
	return slices.ContainsFunc(g.Kinds, func(row GridRow) bool {
		return slices.ContainsFunc(row.Cells, func(cell GridCell) bool { return cell.Cannot > 0 })
	})
}

func (g AgentGrid) anyGains() bool {
	return slices.ContainsFunc(g.Kinds, func(row GridRow) bool {
		return slices.ContainsFunc(row.Cells, func(cell GridCell) bool { return cell.Gains+cell.Partly > 0 })
	})
}

type AgentGrid struct {
	Agents []string
	Kinds  []GridRow
}

type GridRow struct {
	Label string
	Kept  bool
	Cells []GridCell
}

type GridCell struct{ Has, Gains, Partly, Cannot int }

type flow int

const (
	flowNone flow = iota
	flowHas
	flowGains
	flowPartly
	flowCannot
)

func (c *firstRunChoices) heldBySibling(ch *choice, tool string) bool {
	return perTool(ch.cand.it.Kind) && slices.ContainsFunc(c.items, func(other *choice) bool {
		_, holds := other.versions[tool]
		return holds && other != ch && other.group == GroupKept && versionName(other) == versionName(ch)
	})
}

func (c *firstRunChoices) flowOf(ch *choice, tool string) flow {
	if _, has := ch.versions[tool]; has {
		return flowHas
	}
	_, own := ch.kept[tool]
	switch {
	case own && c.heldBySibling(ch, tool):
		return flowNone
	case own:
		return flowHas
	case ch.group == GroupKept:
		return flowNone
	case slices.Contains(ch.partly, tool):
		return flowPartly
	case slices.Contains(ch.reach, tool):
		return flowGains
	case slices.Contains(ch.unsupported, tool):
		return flowCannot
	}
	return flowNone
}

func (c *GridCell) add(f flow) {
	switch f {
	case flowHas:
		c.Has++
	case flowGains:
		c.Gains++
	case flowPartly:
		c.Partly++
	case flowCannot:
		c.Cannot++
	}
}

func gridColumns(c *firstRunChoices) []string {
	others := slices.DeleteFunc(slices.Clone(c.tools), func(tool string) bool { return tool == c.primary })
	return append([]string{c.primary}, others...)
}

func (c *firstRunChoices) holders(ch *choice) []string {
	return slices.DeleteFunc(gridColumns(c), func(tool string) bool { return c.flowOf(ch, tool) != flowHas })
}

func agentGrid(c *firstRunChoices) AgentGrid {
	columns := gridColumns(c)
	rows := map[string]*GridRow{}
	for _, ch := range c.items {
		flows := make([]flow, len(columns))
		for at, tool := range columns {
			flows[at] = c.flowOf(ch, tool)
		}
		if !slices.ContainsFunc(flows, func(f flow) bool { return f != flowNone }) {
			continue
		}
		label := itemLabel(ch)
		row := rows[label]
		if row == nil {
			row = &GridRow{Label: pluralTitle(label), Kept: true, Cells: make([]GridCell, len(columns))}
			rows[label] = row
		}
		row.Kept = row.Kept && ch.group == GroupKept
		for at, f := range flows {
			row.Cells[at].add(f)
		}
	}
	if len(rows) == 0 {
		return AgentGrid{}
	}
	grid := AgentGrid{Agents: make([]string, len(columns))}
	for at, tool := range columns {
		grid.Agents[at] = agentName(tool)
	}
	byRankThenName := func(a, b string) int { return cmp.Or(kindRank(a)-kindRank(b), strings.Compare(a, b)) }
	for _, label := range slices.SortedFunc(maps.Keys(rows), byRankThenName) {
		grid.Kinds = append(grid.Kinds, *rows[label])
	}
	return grid
}

func pluralTitle(label string) string {
	plural := strings.TrimPrefix(counted(0, label), "0 ")
	first, size := utf8.DecodeRuneInString(plural)
	return string(unicode.ToUpper(first)) + plural[size:]
}

func gainsLines(c *firstRunChoices) []string {
	columns := gridColumns(c)
	width := 0
	for _, tool := range columns {
		width = max(width, textColumns(agentName(tool)))
	}
	lines := make([]string, len(columns))
	for at, tool := range columns {
		lines[at] = fmt.Sprintf("%-*s  %s", width, agentName(tool), gainsText(c, tool))
	}
	return lines
}

func gainsText(c *firstRunChoices, tool string) string {
	var gains, partly, cannot kindCount
	for _, ch := range c.items {
		switch c.flowOf(ch, tool) {
		case flowGains:
			gains.add(itemLabel(ch))
		case flowPartly:
			gains.add(itemLabel(ch))
			partly.add(itemLabel(ch))
		case flowCannot:
			cannot.add(itemLabel(ch))
		}
	}
	text := "gains " + orNothing(gains.String())
	if partly.total() > 0 {
		text += "; takes " + partly.String() + " only partly"
	}
	if cannot.total() > 0 {
		text += "; cannot take " + cannot.String()
	}
	return text
}
