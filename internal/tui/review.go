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
	boxFrame      = 4
	boxGap        = 1
	minSideBox    = 30
	reviewLines   = 10
	nothingToShow = "no differing lines to show"
)

type reviewLayout struct {
	limit              int
	help, onlySelected bool
}

func (p *Prompter) Review(diffs []doctor.DiffView) ([]int, error) {
	if len(diffs) == 0 {
		return nil, nil
	}
	chosen := make([]int, len(diffs))
	for at, diff := range diffs {
		if len(diff.Versions) == 0 {
			return nil, fmt.Errorf("review %s %s: nothing to choose from", diff.Kind, doctor.Printable(diff.Name))
		}
		chosen[at] = min(max(diff.Chosen, 0), len(diff.Versions)-1)
	}
	if err := p.run("review the differences", p.reviewScreen(diffs, chosen)); err != nil {
		return nil, err
	}
	for at, diff := range diffs {
		p.settle(diffTitle(diff), useVersion(diff.Versions[chosen[at]].Agent))
	}
	return chosen, nil
}

func diffTitle(diff doctor.DiffView) string {
	return doctor.Printable(diff.Kind + " " + diff.Name)
}

func useVersion(agent string) string { return doctor.Printable(agent) + "'s version" }

func (p *Prompter) reviewScreen(diffs []doctor.DiffView, chosen []int) *screen {
	fields := make([]huh.Field, len(diffs))
	groups := make([]*huh.Group, len(diffs))
	for at, diff := range diffs {
		options := make([]huh.Option[int], len(diff.Versions))
		for index, version := range diff.Versions {
			options[index] = huh.NewOption("Use "+useVersion(version.Agent), index)
		}
		fields[at] = huh.NewSelect[int]().Options(options...).Inline(true).Value(&chosen[at])
		groups[at] = huh.NewGroup(fields[at])
	}
	keys := huh.NewDefaultKeyMap()
	keys.Select.Filter.SetKeys()
	keys.Select.Prev.SetKeys("shift+tab")
	keys.Select.Next.SetKeys("enter", "tab")
	s := p.screen(reviewTheme(p.styles), keys, groups...)
	s.chips = []chip{{"←→", "choose"}, {"enter", "next"}, {"esc", "cancel"}}
	shown := func() (int, reviewLayout) {
		field := s.form.GetFocusedField()
		at := max(slices.IndexFunc(fields, func(f huh.Field) bool { return f == field }), 0)
		return at, p.reviewLayout(diffs[at], chosen[at])
	}
	s.header = func() string {
		at, layout := shown()
		s.hideHelp = !layout.help
		position := fmt.Sprintf("Difference %d of %d", at+1, len(diffs))
		return p.renderDiff(position, diffs[at], chosen[at], layout)
	}
	return s
}

func (p *Prompter) reviewLayout(diff doctor.DiffView, selected int) reviewLayout {
	_, rows := p.size()
	fits := func(layout reviewLayout) bool {
		needed := lipgloss.Height(p.renderDiff("", diff, selected, layout)) + 2
		if layout.help {
			needed += helpRows
		}
		return needed < rows
	}
	var layouts []reviewLayout
	for _, help := range []bool{true, false} {
		for limit := reviewLines; limit > 1; limit-- {
			layouts = append(layouts, reviewLayout{limit: limit, help: help})
		}
	}
	for limit := reviewLines; limit > 1; limit-- {
		layouts = append(layouts, reviewLayout{limit: limit, onlySelected: true})
	}
	if at := slices.IndexFunc(layouts, fits); at >= 0 {
		return layouts[at]
	}
	return layouts[len(layouts)-1]
}

func (p *Prompter) renderDiff(position string, diff doctor.DiffView, selected int, layout reviewLayout) string {
	st := p.styles()
	width := p.summaryWidth()
	bold := lipgloss.NewStyle().Bold(true)
	kind := doctor.Printable(diff.Kind)
	room := width - lipgloss.Width(position) - lipgloss.Width(kind) - 3
	header := st.title.Render(position) + "  " + kind + " " + bold.Render(shorten(doctor.Printable(diff.Name), room))

	shown := make([]int, 0, len(diff.Versions))
	for at := range diff.Versions {
		if !layout.onlySelected || at == selected {
			shown = append(shown, at)
		}
	}
	side, stacked := boxColumns(width, len(shown))
	boxes := make([]box, len(shown))
	for index, at := range shown {
		boxes[index] = box{border: st.gray.GetForeground(), body: p.boxBody(diff, at, selected, side-boxFrame, layout.limit)}
		if at == selected {
			boxes[index].border = st.fuchsia
		}
	}
	return header + "\n" + joinedBoxes(boxes, stacked)
}

type box struct {
	border color.Color
	body   []string
}

func boxColumns(width, count int) (side int, stacked bool) {
	side = (width - boxGap*(count-1)) / count
	if side < minSideBox {
		return width, true
	}
	return side, false
}

func joinedBoxes(boxes []box, stacked bool) string {
	inner, tallest := 0, 0
	for _, b := range boxes {
		for _, line := range b.body {
			inner = max(inner, lipgloss.Width(line))
		}
		tallest = max(tallest, len(b.body))
	}
	drawn := make([]string, 0, 2*len(boxes))
	for index, b := range boxes {
		if !stacked {
			b.body = append(b.body, make([]string, tallest-len(b.body))...)
			if index > 0 {
				drawn = append(drawn, strings.Repeat(" ", boxGap))
			}
		}
		drawn = append(drawn, bordered(b, inner+boxFrame))
	}
	if stacked {
		return strings.Join(drawn, "\n")
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, drawn...)
}

func (p *Prompter) boxBody(diff doctor.DiffView, at, selected, room, limit int) []string {
	st := p.styles()
	version := diff.Versions[at]
	agent := doctor.Printable(version.Agent)
	name := lipgloss.NewStyle().Bold(true)
	colour, label := st.red, ""
	if at == selected {
		name = name.Foreground(st.fuchsia)
		colour, label = st.green, "chosen"
		if version.Primary {
			label = "primary"
		}
	}
	title := name.Render(shorten(agent, room-len(label)-2))
	if label != "" {
		title += "  " + st.gray.Render(label)
	}
	return append([]string{title}, versionLines(st, version, diff.OwnLines(at), colour, room, limit)...)
}

func unshown(version doctor.DiffVersion) string {
	switch {
	case version.Differs == 1:
		return "1 line differs, not shown"
	case version.Differs > 1:
		return fmt.Sprintf("%d lines differ, not shown", version.Differs)
	case version.Lacks == 1:
		return "lacks 1 line the others have"
	case version.Lacks > 1:
		return fmt.Sprintf("lacks %d lines the others have", version.Lacks)
	}
	return nothingToShow
}

func versionLines(st styles, version doctor.DiffVersion, own []string, colour color.Color, room, limit int) []string {
	if len(own) == 0 {
		var lines []string
		for line := range strings.SplitSeq(lipgloss.Wrap(unshown(version), max(room, 1), ""), "\n") {
			lines = append(lines, st.gray.Render(strings.TrimRight(line, " ")))
		}
		return lines
	}
	total := max(version.Differs, len(own))
	if total > len(own) || len(own) > limit {
		own = own[:min(len(own), limit-1)]
	}
	hidden := total - len(own)
	style := lipgloss.NewStyle().Foreground(colour)
	lines := make([]string, 0, len(own)+1)
	for _, line := range own {
		line = shorten(doctor.Printable(line), room)
		if line != "" {
			line = style.Render(line)
		}
		lines = append(lines, line)
	}
	if hidden > 0 {
		lines = append(lines, st.gray.Render(shorten(fmt.Sprintf("… %d more", hidden), room)))
	}
	return lines
}

func bordered(b box, width int) string {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(b.border).
		Padding(0, 1).
		Width(width).
		Render(strings.Join(b.body, "\n"))
}
