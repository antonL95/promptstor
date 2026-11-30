package tui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	knownTitle     = "Known limits"
	knownSubtitle  = "(these stay until your setup changes)"
	knownCollapsed = "%d known limits, see promptstor status"
	widePill       = 13
	causeIndent    = 4
)

func (p *Prompter) Drift(v doctor.DriftView, actions []string, def int) (int, error) {
	if len(actions) == 0 {
		p.print(p.renderDriftReport(v, summaryLayout{}) + "\n")
		return 0, nil
	}
	at := min(max(def, 0), len(actions)-1)
	s, above := p.driftScreen(v, actions, &at)
	if above != "" {
		p.print(above + "\n\n")
	}
	lead := doctor.Printable(v.Lead)
	if err := p.run(lead, s); err != nil {
		return 0, err
	}
	p.settle(lead, parseOptions(actions, uncut)[at].label)
	return at, nil
}

func (p *Prompter) driftScreen(v doctor.DriftView, actions []string, at *int) (s *screen, above string) {
	parsed := parseOptions(actions, uncut)
	field := huh.NewSelect[int]().Options(indexed(parsed)...).Value(at)
	s = p.screen(listTheme(p.styles), huh.NewDefaultKeyMap(), huh.NewGroup(field))
	s.options = parsed
	s.reselect = func() { field.Value(at) }
	s.chips = []chip{{"↑↓", "move"}, {"enter", "choose"}, {"esc", "cancel"}}
	render := func(layout summaryLayout) string { return p.renderDriftReport(v, layout) }
	layout, fits := p.fittingLayout(render, len(actions))
	if !fits {
		return s, render(summaryLayout{})
	}
	s.header = func() string { return render(layout) }
	s.hideHelp = !layout.help
	if layout.collapsed && collapses(v.Known) {
		above = p.knownBlock(v.Known)
	}
	return s, above
}

func (p *Prompter) renderDriftReport(v doctor.DriftView, layout summaryLayout) string {
	st := p.styles()
	width := p.summaryWidth()
	badge := lipgloss.NewStyle().Background(st.fuchsia).Foreground(inkOn(st.fuchsia)).Bold(true).Padding(0, 1).Render("PromptStor")
	state, colour := "DRIFT", st.yellow
	if v.InSync {
		state, colour = "IN SYNC", st.green
	}
	blocks := []string{hungStyled(badge+" ", doctor.Printable(v.Header), width, st.gray)}
	status := hungStyled(pill(state, colour)+"  ", doctor.Printable(v.Lead), width, lipgloss.NewStyle().Bold(true))
	if len(v.Rows) > 0 {
		status += "\n" + driftTable(st, v.Rows, width, !layout.borderless)
	}
	blocks = append(blocks, status)
	switch {
	case len(v.Known) == 0:
	case layout.collapsed && collapses(v.Known):
		blocks = append(blocks, strings.Join(hung(knownMark(st, doctor.KnownCannot)+" ", fmt.Sprintf(knownCollapsed, len(v.Known)), width), "\n"))
	default:
		blocks = append(blocks, p.knownBlock(v.Known))
	}
	return strings.Join(blocks, "\n\n")
}

func hungStyled(first, text string, width int, style lipgloss.Style) string {
	margin := lipgloss.Width(first)
	lines := wrappedTo(text, max(width-margin, minAnswer))
	for at, line := range lines {
		lead := strings.Repeat(" ", margin)
		if at == 0 {
			lead = first
		}
		lines[at] = lead + style.Render(line)
	}
	return strings.Join(lines, "\n")
}

func collapses(known []doctor.KnownLine) bool { return len(known) > 1 }

func driftTable(st styles, rows []doctor.DriftRow, width int, bordered bool) string {
	labelled := pillColumns
	if slices.ContainsFunc(rows, func(row doctor.DriftRow) bool { return row.Group == doctor.DriftFixByHand }) {
		labelled = widePill
	}
	frame := 0
	if bordered {
		frame = 2
	}
	room := max(width-frame-labelled-4*cellPadding, minAnswer)
	t := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(st.indigo)).
		BorderTop(bordered).BorderBottom(bordered).BorderLeft(bordered).BorderRight(bordered).
		BorderColumn(false).BorderRow(false).BorderHeader(false).
		StyleFunc(func(int, int) lipgloss.Style { return lipgloss.NewStyle().Padding(0, cellPadding) })
	for _, row := range rows {
		label, background := driftPill(st, row.Group)
		value := doctor.Printable(row.Text)
		if row.Choice != "" {
			value += "  " + st.gray.Render(doctor.Printable(row.Choice))
		}
		t.Row(pillOf(label, background, labelled), strings.Join(wrappedTo(value, room), "\n"))
	}
	return t.Render()
}

func driftPill(st styles, group doctor.DriftGroup) (string, color.Color) {
	switch group {
	case doctor.DriftDecide:
		return "DECIDE", st.yellow
	case doctor.DriftSync:
		return "SYNC", st.green
	case doctor.DriftFixByHand:
		return "FIX BY HAND", st.red
	}
	return "KNOWN", st.gray.GetForeground()
}

func knownMark(st styles, mark doctor.KnownMark) string {
	if mark == doctor.KnownCannot || mark == doctor.KnownPartly {
		return lipgloss.NewStyle().Foreground(st.yellow).Render(doctor.KnownSign(mark))
	}
	return st.gray.Render(doctor.KnownSign(mark))
}

func (p *Prompter) knownBlock(known []doctor.KnownLine) string {
	st := p.styles()
	width := p.summaryWidth()
	agents, phrases := 0, 0
	for _, line := range known {
		agents = max(agents, lipgloss.Width(doctor.Printable(line.Agent)))
		phrases = max(phrases, lipgloss.Width(doctor.Printable(doctor.KnownPhrase(line))))
	}
	title := lipgloss.NewStyle().Bold(true).Render(knownTitle) + " " + st.gray.Render(knownSubtitle)
	lines := []string{title}
	for _, line := range known {
		lines = append(lines, knownRows(st, line, agents, phrases, width)...)
	}
	return strings.Join(lines, "\n")
}

func knownRows(st styles, line doctor.KnownLine, agents, phrases, width int) []string {
	head := "  " + knownMark(st, line.Mark) + " " + padded(doctor.Printable(line.Agent), agents) + "  "
	if phrases > 0 {
		phrase := doctor.Printable(doctor.KnownPhrase(line))
		if what := doctor.Printable(line.What); what != "" {
			phrase = strings.Replace(phrase, what, lipgloss.NewStyle().Bold(true).Render(what), 1)
		}
		head += padded(phrase, phrases) + "  "
	}
	cause := doctor.Printable(line.Cause)
	indent := lipgloss.Width(head)
	if room := width - indent; room >= minAnswer && (lipgloss.Width(cause) <= room || room >= minBarColumns) {
		rows := wrappedTo(cause, room)
		for at := range rows {
			lead := strings.Repeat(" ", indent)
			if at == 0 {
				lead = head
			}
			rows[at] = lead + st.gray.Render(rows[at])
		}
		return rows
	}
	rows := wrappedTo(strings.TrimRight(head, " "), width)
	for _, text := range wrappedTo(cause, width-causeIndent) {
		rows = append(rows, strings.Repeat(" ", causeIndent)+st.gray.Render(text))
	}
	return rows
}

func padded(text string, width int) string {
	return text + strings.Repeat(" ", max(width-lipgloss.Width(text), 0))
}
