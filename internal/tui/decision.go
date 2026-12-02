package tui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	decisionContext  = 1
	minDecisionLines = 4
	emptySide        = "empty"
	removedSide      = "removed from the library"
)

func (p *Prompter) Decide(v doctor.DecisionView, options []string, def int) (int, error) {
	if len(options) == 0 {
		return 0, fmt.Errorf("ask %q: nothing to choose from", v.Title)
	}
	at := min(max(def, 0), len(options)-1)
	s, above := p.decisionScreen(v, options, &at)
	if above != "" {
		p.print(above + "\n\n")
	}
	title := doctor.Printable(v.Title)
	if err := p.run(title, s); err != nil {
		return 0, err
	}
	p.settle(title, parseOptions(options, uncut)[at].label)
	return at, nil
}

func (p *Prompter) decisionScreen(v doctor.DecisionView, options []string, at *int) (s *screen, above string) {
	parsed := parseOptions(options, uncut)
	field := huh.NewSelect[int]().Options(indexed(parsed)...).Value(at)
	s = p.screen(listTheme(p.styles), huh.NewDefaultKeyMap(), huh.NewGroup(field))
	s.options = parsed
	s.reselect = func() { field.Value(at) }
	s.chips = []chip{{"↑↓", "move"}, {"enter", "choose"}, {"esc", "cancel"}}
	_, rows := p.size()
	for _, help := range []bool{true, false} {
		for limit := reviewLines; limit >= minDecisionLines; limit-- {
			needed := lipgloss.Height(p.renderDecision(v, limit)) + 1 + len(options)
			if help {
				needed += helpRows
			}
			if needed < rows {
				s.header = func() string { return p.renderDecision(v, limit) }
				s.hideHelp = !help
				return s, ""
			}
		}
	}
	return s, p.renderDecision(v, reviewLines)
}

func (p *Prompter) renderDecision(v doctor.DecisionView, limit int) string {
	st := p.styles()
	width := p.summaryWidth()
	lead, margin := "", ""
	if position := doctor.Printable(v.Position); position != "" {
		lead = st.gray.Render(position) + "  "
		margin = strings.Repeat(" ", lipgloss.Width(lead))
	}
	blocks := []string{hungStyled(lead, doctor.Printable(v.Title), width, st.title)}
	if v.Where != "" {
		blocks = append(blocks, hungStyled(margin, doctor.Printable(v.Where), width, st.gray))
	}
	if v.Detail != "" {
		blocks = append(blocks, hungStyled(margin, doctor.Printable(v.Detail), width, lipgloss.NewStyle()))
	}
	if v.Library != "" || v.Edit != "" || v.Removed {
		blocks = append(blocks, decisionBoxes(st, v, width, limit))
	}
	return strings.Join(blocks, "\n")
}

func decisionBoxes(st styles, v doctor.DecisionView, width, limit int) string {
	side, stacked := boxColumns(width, 2)
	room := side - boxFrame
	diff := v.Lines()
	library := box{border: st.indigo, body: []string{boxTitle(st.indigo, doctor.LabelLibrary)}}
	switch {
	case v.Removed:
		library.body = append(library.body, grayWrapped(st, removedSide, room)...)
	case v.Held:
		library.body = append(library.body, grayWrapped(st, doctor.NotInThisSync, room)...)
	default:
		library.body = append(library.body, sideRows(st, diff, '-', st.red, room, limit)...)
	}
	edit := box{border: st.fuchsia, body: []string{boxTitle(st.fuchsia, doctor.LabelEdit)}}
	edit.body = append(edit.body, sideRows(st, diff, '+', st.green, room, limit)...)
	return joinedBoxes([]box{library, edit}, stacked)
}

func boxTitle(colour color.Color, label string) string {
	return lipgloss.NewStyle().Bold(true).Foreground(colour).Render(label)
}

func grayWrapped(st styles, text string, room int) []string {
	rows := wrappedTo(text, max(room, 1))
	for at, row := range rows {
		rows[at] = st.gray.Render(row)
	}
	return rows
}

type sideRow struct {
	text  string
	after int
}

func sideRows(st styles, diff []doctor.DiffLine, own byte, colour color.Color, room, limit int) []string {
	near := nearChanges(diff)
	style := lipgloss.NewStyle().Foreground(colour)
	var rows []sideRow
	total, skipped, shown := 0, 0, false
	gap := func() {
		switch {
		case skipped == 0:
			return
		case shown:
			rows = append(rows, sideRow{st.gray.Render("…"), total})
		default:
			rows = append(rows, sideRow{st.gray.Render(shorten(fmt.Sprintf("… %d above", skipped), room)), total})
		}
		skipped = 0
	}
	for at, line := range diff {
		if line.Op != ' ' && line.Op != own {
			continue
		}
		if !near[at] {
			total, skipped = total+1, skipped+1
			continue
		}
		gap()
		shown = true
		text := doctor.Printable(line.Text)
		if line.Op != own {
			total++
			rows = append(rows, sideRow{shorten(text, room), total})
			continue
		}
		wrapped := wrappedTo(text, max(room, 1))
		for index, row := range wrapped {
			if index == len(wrapped)-1 {
				total++
			}
			if row != "" {
				row = style.Render(row)
			}
			rows = append(rows, sideRow{row, total})
		}
	}
	if total == 0 {
		return []string{st.gray.Render(emptySide)}
	}
	whole := len(rows) <= limit && skipped == 0
	if !whole {
		rows = rows[:min(len(rows), limit-1)]
	}
	texts := make([]string, 0, len(rows)+1)
	for _, row := range rows {
		texts = append(texts, row.text)
	}
	if !whole {
		hidden := total
		if len(rows) > 0 {
			hidden -= rows[len(rows)-1].after
		}
		if hidden > 0 {
			texts = append(texts, st.gray.Render(shorten(fmt.Sprintf("… %d more", hidden), room)))
		}
	}
	return texts
}

func nearChanges(diff []doctor.DiffLine) []bool {
	changed := func(line doctor.DiffLine) bool { return line.Op != ' ' }
	all := !slices.ContainsFunc(diff, changed)
	near := make([]bool, len(diff))
	for at := range diff {
		window := diff[max(at-decisionContext, 0):min(at+decisionContext+1, len(diff))]
		near[at] = all || slices.ContainsFunc(window, changed)
	}
	return near
}
