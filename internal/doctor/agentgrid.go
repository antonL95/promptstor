package doctor

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const leadFormat = "Every agent gets everything shared. Where two disagree, %s's version is used."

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

func flowOf(ch *choice, tool string) flow {
	if _, has := ch.versions[tool]; has {
		return flowHas
	}
	switch {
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

func agentGrid(c *firstRunChoices) AgentGrid {
	columns := gridColumns(c)
	rows := map[string]*GridRow{}
	for _, ch := range c.items {
		flows := make([]flow, len(columns))
		for at, tool := range columns {
			flows[at] = flowOf(ch, tool)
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
	for _, label := range slices.SortedFunc(maps.Keys(rows), func(a, b string) int { return kindRank(a) - kindRank(b) }) {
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
		switch flowOf(ch, tool) {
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
