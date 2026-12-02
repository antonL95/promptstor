package tui

import (
	"fmt"
	"image/color"
	"regexp"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	noteIndent  = 2
	cellPadding = 1
	helpRows    = 2
	countGap    = " · "
)

var digits = regexp.MustCompile(`\d+`)

type summaryLayout struct{ help, collapsed, borderless bool }

var summaryLayouts = []summaryLayout{
	{help: true},
	{},
	{collapsed: true},
	{collapsed: true, borderless: true},
}

func (p *Prompter) Summary(v doctor.SummaryView, actions []string, def int) (int, error) {
	if len(actions) == 0 {
		p.print(p.renderSummary(v, summaryLayout{}) + "\n")
		return 0, nil
	}
	at := min(max(def, 0), len(actions)-1)
	s, above := p.summaryScreen(v, actions, &at)
	if above != "" {
		p.print(above + "\n\n")
	}
	if err := p.run(v.Title, s); err != nil {
		return 0, err
	}
	p.settle(doctor.Printable(v.Title), parseOptions(actions, uncut)[at].label)
	return at, nil
}

func (p *Prompter) summaryScreen(v doctor.SummaryView, actions []string, at *int) (s *screen, above string) {
	parsed := parseOptions(actions, uncut)
	field := huh.NewSelect[int]().Options(indexed(parsed)...).Value(at)
	s = p.screen(listTheme(p.styles), huh.NewDefaultKeyMap(), huh.NewGroup(field))
	s.options = parsed
	s.reselect = func() { field.Value(at) }
	s.chips = []chip{{"↑↓", "move"}, {"enter", "choose"}, {"esc", "cancel"}}
	layout, fits := p.fittingLayout(func(layout summaryLayout) string { return p.renderSummary(v, layout) }, len(actions))
	if !fits {
		return s, p.renderSummary(v, summaryLayout{})
	}
	s.header = func() string { return p.renderSummary(v, layout) }
	s.hideHelp = !layout.help
	notes := logicalNotes(v.Notes)
	if layout.collapsed && !slices.Equal(notes, collapsedNotes(notes, p.summaryWidth())) {
		above = p.renderNotes(notes)
	}
	return s, above
}

func (p *Prompter) fittingLayout(render func(summaryLayout) string, actions int) (summaryLayout, bool) {
	_, rows := p.size()
	for _, layout := range summaryLayouts {
		needed := lipgloss.Height(render(layout)) + 1 + actions
		if layout.help {
			needed += helpRows
		}
		if needed < rows {
			return layout, true
		}
	}
	return summaryLayout{}, false
}

func (p *Prompter) summaryWidth() int { return max(p.width()-1, minAnswer) }

func (p *Prompter) renderSummary(v doctor.SummaryView, layout summaryLayout) string {
	st := p.styles()
	width := p.summaryWidth()
	parts := []string{st.title.Render(lipgloss.Wrap(doctor.Printable(v.Title), width, ""))}
	if v.Only != "" {
		parts = append(parts, indented(doctor.Printable(v.Only), width))
	}
	if v.Lead != "" {
		parts = append(parts, lipgloss.Wrap(doctor.Printable(v.Lead), width, ""))
	}
	grid, asText := gridParts(st, v, width, !layout.borderless)
	parts = append(parts, grid...)
	rows := v.Rows
	if asText && v.Kept != "" {
		rows = append([]doctor.SummaryRow{{Group: doctor.GroupKept, Value: v.Kept}}, rows...)
	}
	if len(rows) > 0 {
		parts = append(parts, summaryTable(st, rows, width, !layout.borderless))
	}
	notes := logicalNotes(v.Notes)
	if layout.collapsed {
		notes = collapsedNotes(notes, width)
	}
	if len(notes) > 0 {
		parts = append(parts, p.renderNotes(notes))
	}
	for _, line := range v.Also {
		parts = append(parts, st.gray.Render(indented(doctor.Printable(line), width)))
	}
	return strings.Join(parts, "\n")
}

func summaryTable(st styles, rows []doctor.SummaryRow, width int, bordered bool) string {
	frame := 0
	if bordered {
		frame = 2
	}
	room := max(width-frame-pillColumns-4*cellPadding, minAnswer)
	t := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(st.indigo)).
		BorderTop(bordered).BorderBottom(bordered).BorderLeft(bordered).BorderRight(bordered).
		BorderColumn(false).BorderRow(false).BorderHeader(false).
		StyleFunc(func(int, int) lipgloss.Style { return lipgloss.NewStyle().Padding(0, cellPadding) })
	for _, row := range rows {
		label, background := groupPill(st, row.Group)
		t.Row(pill(label, background), groupValue(st, row, room))
	}
	return t.Render()
}

func groupPill(st styles, group doctor.Group) (string, color.Color) {
	switch group {
	case doctor.GroupShared:
		return "SHARED", st.green
	case doctor.GroupKept:
		return "KEPT", st.indigo
	case doctor.GroupDifferent:
		return "DIFFERS", st.yellow
	}
	return "SKIPPED", st.gray.GetForeground()
}

func groupValue(st styles, row doctor.SummaryRow, room int) string {
	value := doctor.Printable(row.Value)
	if row.Group != doctor.GroupLeftAlone {
		value = strings.ReplaceAll(value, ", ", countGap)
	}
	lines := strings.Split(lipgloss.Wrap(value, room, ""), "\n")
	for at, line := range lines {
		line = strings.TrimRight(line, " ")
		switch row.Group {
		case doctor.GroupShared:
			line = highlightCounts(line, st.green)
		case doctor.GroupDifferent:
			line = highlightCounts(line, st.yellow)
		case doctor.GroupLeftAlone:
			line = st.gray.Render(line)
		}
		lines[at] = line
	}
	return strings.Join(lines, "\n")
}

func highlightCounts(line string, colour color.Color) string {
	style := lipgloss.NewStyle().Foreground(colour).Bold(true)
	return digits.ReplaceAllStringFunc(line, func(count string) string { return style.Render(count) })
}

func logicalNotes(lines []string) []string {
	var notes []string
	for _, line := range lines {
		continued, found := strings.CutPrefix(line, "  ")
		if found && len(notes) > 0 {
			notes[len(notes)-1] += " " + strings.TrimLeft(continued, " ")
			continue
		}
		notes = append(notes, line)
	}
	return notes
}

func collapsedNotes(notes []string, width int) []string {
	if len(wrappedNotes(notes, width)) < 2 {
		return notes
	}
	hidden := 0
	for _, note := range notes {
		more := 1
		if _, err := fmt.Sscanf(note, doctor.MoreNotesFormat, &more); err != nil {
			more = 1
		}
		hidden += more
	}
	return []string{fmt.Sprintf(doctor.MoreNotesFormat, hidden)}
}

func wrappedNotes(notes []string, width int) []string {
	var lines []string
	for _, note := range notes {
		lines = append(lines, strings.Split(lipgloss.Wrap(doctor.Printable(note), width-noteIndent, ""), "\n")...)
	}
	return lines
}

func (p *Prompter) renderNotes(notes []string) string {
	mark := lipgloss.NewStyle().Foreground(p.styles().yellow).Render("!") + " "
	width := p.summaryWidth()
	var lines []string
	for _, note := range notes {
		wrapped := wrappedNotes([]string{note}, width)
		for at, line := range wrapped {
			prefix := strings.Repeat(" ", noteIndent)
			if at == 0 {
				prefix = mark
			}
			wrapped[at] = prefix + strings.TrimRight(line, " ")
		}
		lines = append(lines, wrapped...)
	}
	return strings.Join(lines, "\n")
}

func indented(text string, width int) string {
	margin := strings.Repeat(" ", noteIndent)
	lines := strings.Split(lipgloss.Wrap(text, width-noteIndent, ""), "\n")
	for at, line := range lines {
		lines[at] = margin + strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}
