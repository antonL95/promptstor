package tui

import (
	"cmp"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	sharedHeadline = "Your agents now share one setup"
	needsYou       = "Needs you, run promptstor doctor"
	statusCommand  = "promptstor status"
)

func (p *Prompter) Result(v doctor.ResultView) {
	p.print("\n" + p.renderResult(v) + "\n")
}

func (p *Prompter) renderResult(v doctor.ResultView) string {
	st := p.styles()
	width := p.summaryWidth()
	headline := cmp.Or(doctor.Printable(v.Headline), sharedHeadline)
	success := lipgloss.NewStyle().Foreground(st.green).Bold(true)
	blocks := []string{styledLines(success, hung("✓ ", headline, width))}
	if len(v.Agents) > 0 {
		blocks = append(blocks, agentTree(st, v.Agents, width))
	}
	blocks = append(blocks, nextSteps(st, v, width))
	if len(v.Problems) > 0 {
		blocks = append(blocks, problemBlock(st, v.Problems, width))
	}
	if v.CodexHooks {
		blocks = append(blocks, strings.Join(hung("", "Note: "+doctor.NoteCodexHooks+".", width), "\n"))
	}
	return strings.Join(blocks, "\n\n")
}

func agentTree(st styles, agents []doctor.ResultAgent, width int) string {
	named := 0
	for _, agent := range agents {
		named = max(named, lipgloss.Width(doctor.Printable(agent.Name)))
	}
	var lines []string
	for at, agent := range agents {
		branch, rail := "├─", "│"
		if at == len(agents)-1 {
			branch, rail = "└─", " "
		}
		mark := lipgloss.NewStyle().Foreground(st.green).Render("✓")
		if agent.Partial {
			mark = lipgloss.NewStyle().Foreground(st.yellow).Render("!")
		}
		name := doctor.Printable(agent.Name)
		first := st.gray.Render(branch) + " " + mark + " " + lipgloss.NewStyle().Bold(true).Render(name)
		gap := strings.Repeat(" ", named-lipgloss.Width(name)+2)
		column := lipgloss.Width(first) + len(gap)
		body := agentBody(st, agent, max(width-column, minAnswer))
		if len(body) == 0 {
			lines = append(lines, first)
			continue
		}
		lines = append(lines, first+gap+body[0])
		margin := st.gray.Render(rail) + strings.Repeat(" ", column-1)
		for _, line := range body[1:] {
			lines = append(lines, margin+line)
		}
	}
	return strings.Join(lines, "\n")
}

func agentBody(st styles, agent doctor.ResultAgent, room int) []string {
	got, note := doctor.Printable(agent.Got), doctor.Printable(agent.Note)
	detail := got
	switch {
	case note == "":
	case !agent.Partial || got == "":
		detail = st.gray.Render(note)
	default:
		detail = got + st.gray.Render(" · "+note)
	}
	var lines []string
	if detail != "" {
		lines = wrappedTo(detail, room)
	}
	if !agent.Primary {
		return lines
	}
	badge := pill("PRIMARY", st.fuchsia)
	if last := len(lines) - 1; last >= 0 && lipgloss.Width(lines[last])+2+pillColumns <= room {
		lines[last] += "  " + badge
		return lines
	}
	return append(lines, badge)
}

func nextSteps(st styles, v doctor.ResultView, width int) string {
	var lines []string
	step := func(label string, colour color.Color, text string) {
		lines = append(lines, hung(pill(label, colour)+" ", doctor.Printable(text), width)...)
	}
	if v.TryIt != "" {
		step("TRY IT", st.green, v.TryIt)
	}
	if v.Snapshot != "" {
		step("UNDO", st.gray.GetForeground(), doctor.RestoreCommand+v.Snapshot)
	}
	step("DETAILS", st.gray.GetForeground(), statusCommand)
	return strings.Join(lines, "\n")
}

func problemBlock(st styles, problems []string, width int) string {
	marker := lipgloss.NewStyle().Foreground(st.red).Render("●") + " "
	lines := []string{lipgloss.NewStyle().Bold(true).Render(needsYou)}
	for _, problem := range problems {
		lines = append(lines, hung(marker, doctor.Printable(problem), width)...)
	}
	return strings.Join(lines, "\n")
}

func hung(first, text string, width int) []string {
	return hungWith(first, text, width, unstyled)
}

func hungStyled(first, text string, width int, style lipgloss.Style) string {
	styled := func(line string) string { return style.Render(line) }
	return strings.Join(hungWith(first, text, width, styled), "\n")
}

func hungWith(first, text string, width int, style func(string) string) []string {
	margin := lipgloss.Width(first)
	lines := wrappedTo(text, max(width-margin, minAnswer))
	for at, line := range lines {
		lead := strings.Repeat(" ", margin)
		if at == 0 {
			lead = first
		}
		lines[at] = lead + style(line)
	}
	return lines
}

func wrappedTo(text string, width int) []string {
	lines := strings.Split(lipgloss.Wrap(text, width, ""), "\n")
	for at, line := range lines {
		lines[at] = strings.TrimRight(line, " ")
	}
	return lines
}

func styledLines(style lipgloss.Style, lines []string) string {
	for at, line := range lines {
		lines[at] = style.Render(line)
	}
	return strings.Join(lines, "\n")
}
