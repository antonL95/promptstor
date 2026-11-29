package tui

import (
	"fmt"

	"charm.land/lipgloss/v2"
)

func (p *Prompter) Intro(agents []string) {
	st := p.styles()
	badge := lipgloss.NewStyle().
		Background(st.fuchsia).
		Foreground(inkOn(st.fuchsia)).
		Bold(true).
		Padding(0, 1).
		Render("PromptStor")
	noun := "agents"
	if len(agents) == 1 {
		noun = "agent"
	}
	p.print(badge + " " + st.gray.Render(fmt.Sprintf("first run · %d %s found", len(agents), noun)) + "\n\n")
}
