package tui

import (
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	syncColumns    = 3
	widestAgent    = 24
	widestChange   = 28
	pathBreaks     = "/-"
	syncedIndent   = "  "
	stackedIndent  = 2
	columnDividers = syncColumns - 1
)

func (p *Prompter) Ready(v doctor.SyncView, actions []string, def int) (int, error) {
	at := min(max(def, 0), len(actions)-1)
	s, above := p.readyScreen(v, actions, &at)
	if above != "" {
		p.print(above + "\n\n")
	}
	title := v.Title()
	if err := p.run(title, s); err != nil {
		return 0, err
	}
	p.settle(title, parseOptions(actions, uncut)[at].label)
	return at, nil
}

func (p *Prompter) readyScreen(v doctor.SyncView, actions []string, at *int) (s *screen, above string) {
	parsed := parseOptions(actions, uncut)
	field := huh.NewSelect[int]().Options(indexed(parsed)...).Value(at)
	s = p.screen(listTheme(p.styles), huh.NewDefaultKeyMap(), huh.NewGroup(field))
	s.options = parsed
	s.reselect = func() { field.Value(at) }
	s.chips = []chip{{"↑↓", "move"}, {"enter", "choose"}, {"esc", "cancel"}}
	render := func(layout summaryLayout) string { return p.renderReady(v, layout) }
	layout, fits := p.fittingLayout(render, len(actions))
	if !fits {
		return s, render(summaryLayout{})
	}
	s.header = func() string { return render(layout) }
	s.hideHelp = !layout.help
	return s, ""
}

func (p *Prompter) renderReady(v doctor.SyncView, layout summaryLayout) string {
	st := p.styles()
	width := p.summaryWidth()
	title := lipgloss.NewStyle().Bold(true).Render(v.Title()) + " " + st.gray.Render("· "+doctor.ReadyPromise)
	return strings.Join(wrappedTo(title, width), "\n") + "\n" + syncTable(st, v.Files, width, !layout.borderless)
}

func syncTable(st styles, files []doctor.SyncFile, width int, bordered bool) string {
	agents, paths, changes := 0, 0, 0
	for _, f := range files {
		agents = max(agents, lipgloss.Width(doctor.Printable(f.Agent)))
		paths = max(paths, lipgloss.Width(doctor.Printable(f.Dir+f.Name)))
		changes = max(changes, lipgloss.Width(doctor.Printable(f.Change)))
	}
	agents, changes = min(agents, widestAgent), min(changes, widestChange)
	frame := columnDividers
	if bordered {
		frame += 2
	}
	room := width - frame - syncColumns*2*cellPadding - agents - changes
	if room < min(paths, minAnswer) {
		return stackedFiles(st, files, width)
	}
	green := lipgloss.NewStyle().Foreground(st.green)
	t := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(st.indigo)).
		BorderTop(bordered).BorderBottom(bordered).BorderLeft(bordered).BorderRight(bordered).
		BorderColumn(true).BorderRow(false).BorderHeader(false).
		StyleFunc(func(int, int) lipgloss.Style { return lipgloss.NewStyle().Padding(0, cellPadding) })
	for _, f := range files {
		t.Row(
			wrappedCell(doctor.Printable(f.Agent), agents),
			wrappedCell(dimFolder(st, f), room),
			green.Render(wrappedCell(doctor.Printable(f.Change), changes)),
		)
	}
	return t.Render()
}

func dimFolder(st styles, f doctor.SyncFile) string {
	return st.gray.Render(doctor.Printable(f.Dir)) + doctor.Printable(f.Name)
}

func wrappedCell(text string, width int) string {
	if lipgloss.Width(text) <= width {
		return text
	}
	lines := strings.Split(lipgloss.Wrap(text, width, pathBreaks), "\n")
	for at, line := range lines {
		lines[at] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}

func stackedFiles(st styles, files []doctor.SyncFile, width int) string {
	green := lipgloss.NewStyle().Foreground(st.green)
	margin := strings.Repeat(" ", stackedIndent)
	var out []string
	for _, f := range files {
		head := doctor.Printable(f.Agent) + "  " + green.Render(doctor.Printable(f.Change))
		out = append(out, wrappedTo(head, width)...)
		for line := range strings.SplitSeq(wrappedCell(dimFolder(st, f), width-stackedIndent), "\n") {
			out = append(out, margin+line)
		}
	}
	return strings.Join(out, "\n")
}

func (p *Prompter) Synced(v doctor.SyncedView) {
	p.print("\n" + p.renderSynced(v) + "\n")
}

func (p *Prompter) renderSynced(v doctor.SyncedView) string {
	st := p.styles()
	width := p.summaryWidth()
	headline := lipgloss.NewStyle().Bold(true).Render(v.Headline())
	if claim := v.Claim(); claim != "" {
		headline += " " + st.gray.Render(claim)
	}
	mark := lipgloss.NewStyle().Foreground(st.green).Render("✓") + " "
	lines := hung(mark, headline, width)
	if v.Snapshot != "" {
		undo := st.gray.Render(doctor.Printable(doctor.RestoreCommand + v.Snapshot))
		lines = append(lines, hung(syncedIndent+pill("UNDO", st.gray.GetForeground())+" ", undo, width)...)
	}
	for _, note := range v.Notes {
		for _, line := range wrappedTo(doctor.Printable(note), width-len(syncedIndent)) {
			lines = append(lines, syncedIndent+st.gray.Render(line))
		}
	}
	return strings.Join(lines, "\n")
}
