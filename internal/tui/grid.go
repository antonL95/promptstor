package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	emptyCell = "─"
	legendGap = " · "
)

type gridTable struct {
	header []string
	rows   [][]string
}

func gridParts(st styles, v doctor.SummaryView, width int, bordered bool) (parts []string, asText bool) {
	if len(v.Grid.Kinds) == 0 {
		return nil, false
	}
	borders := []bool{false}
	if bordered {
		borders = []bool{true, false}
	}
	for _, border := range borders {
		for _, arranged := range []func(styles, doctor.AgentGrid) gridTable{agentsAcross, kindsAcross} {
			if drawn := arranged(st, v.Grid).render(st, border); lipgloss.Width(drawn) <= width {
				return []string{drawn, gridLegend(st, v.Grid, width)}, false
			}
		}
	}
	for _, line := range v.Gains {
		parts = append(parts, indented(doctor.Printable(line), width))
	}
	return parts, true
}

func agentsAcross(st styles, grid doctor.AgentGrid) gridTable {
	t := gridTable{header: []string{""}}
	for _, agent := range grid.Agents {
		t.header = append(t.header, doctor.Printable(agent))
	}
	for _, kind := range grid.Kinds {
		row := []string{kindName(st, kind)}
		for at := range grid.Agents {
			row = append(row, cellText(st, cellAt(kind, at), kind.Kept))
		}
		t.rows = append(t.rows, row)
	}
	return t
}

func kindsAcross(st styles, grid doctor.AgentGrid) gridTable {
	t := gridTable{header: []string{""}}
	for _, kind := range grid.Kinds {
		t.header = append(t.header, kindName(st, kind))
	}
	for at, agent := range grid.Agents {
		row := []string{doctor.Printable(agent)}
		for _, kind := range grid.Kinds {
			row = append(row, cellText(st, cellAt(kind, at), kind.Kept))
		}
		t.rows = append(t.rows, row)
	}
	return t
}

func cellAt(kind doctor.GridRow, at int) doctor.GridCell {
	if at < len(kind.Cells) {
		return kind.Cells[at]
	}
	return doctor.GridCell{}
}

func kindName(st styles, kind doctor.GridRow) string {
	if kind.Kept {
		return st.gray.Render(doctor.Printable(kind.Label))
	}
	return doctor.Printable(kind.Label)
}

func cellText(st styles, c doctor.GridCell, kept bool) string {
	if c == (doctor.GridCell{}) {
		return st.gray.Render(emptyCell)
	}
	if kept {
		return st.gray.Render(fmt.Sprintf("%d stays", c.Has))
	}
	parts := []string{fmt.Sprint(c.Has)}
	mark := func(count int, format string, style lipgloss.Style) {
		if count > 0 {
			parts = append(parts, style.Render(fmt.Sprintf(format, count)))
		}
	}
	plain := lipgloss.NewStyle()
	mark(c.Gains, "+%d", plain.Foreground(st.green))
	mark(c.Partly, "+%d part", plain.Foreground(st.yellow))
	mark(c.Cannot, "✗%d", plain.Foreground(st.red))
	return strings.Join(parts, " ")
}

func (g gridTable) render(st styles, bordered bool) string {
	cell := lipgloss.NewStyle().Padding(0, cellPadding)
	return table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(st.indigo)).
		BorderTop(bordered).BorderBottom(bordered).BorderLeft(bordered).BorderRight(bordered).
		BorderColumn(bordered).BorderHeader(bordered).BorderRow(false).
		StyleFunc(func(row, _ int) lipgloss.Style {
			if row == table.HeaderRow {
				return cell.Bold(true)
			}
			return cell
		}).
		Headers(g.header...).
		Rows(g.rows...).
		Render()
}

func gridLegend(st styles, grid doctor.AgentGrid, width int) string {
	occurs := func(kept bool, count func(doctor.GridCell) int) bool {
		return slices.ContainsFunc(grid.Kinds, func(kind doctor.GridRow) bool {
			return kind.Kept == kept && slices.ContainsFunc(kind.Cells, func(c doctor.GridCell) bool { return count(c) > 0 })
		})
	}
	var parts []string
	for _, mark := range []struct {
		text  string
		shown bool
	}{
		{"n has today", occurs(false, func(c doctor.GridCell) int { return c.Has + c.Gains + c.Partly + c.Cannot })},
		{"+n gains", occurs(false, func(c doctor.GridCell) int { return c.Gains })},
		{"part only partly", occurs(false, func(c doctor.GridCell) int { return c.Partly })},
		{"✗n cannot take", occurs(false, func(c doctor.GridCell) int { return c.Cannot })},
		{"stays not shared", occurs(true, func(c doctor.GridCell) int { return c.Has })},
	} {
		if mark.shown {
			parts = append(parts, mark.text)
		}
	}
	lines := joinedWithin(parts, legendGap, width-noteIndent)
	for at, line := range lines {
		lines[at] = st.gray.Render(strings.Repeat(" ", noteIndent) + line)
	}
	return strings.Join(lines, "\n")
}

func joinedWithin(parts []string, gap string, width int) []string {
	var lines []string
	for _, part := range parts {
		if last := len(lines) - 1; last >= 0 && lipgloss.Width(lines[last]+gap+part) <= width {
			lines[last] += gap + part
			continue
		}
		lines = append(lines, part)
	}
	return lines
}
