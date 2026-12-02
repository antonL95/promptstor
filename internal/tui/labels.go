package tui

import (
	"math"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	detailGap   = 3
	ellipsis    = "…"
	uncut       = math.MaxInt32
	firstMarker = '\U00100000'
)

type option struct {
	key, label, detail, shownDetail string
	live                            *tickText
}

type tickText struct {
	marker           rune
	ticked, unticked string
}

func (o option) columns() int {
	if o.live == nil {
		return lipgloss.Width(o.key)
	}
	head := strings.TrimSuffix(o.key, string(o.live.marker))
	return lipgloss.Width(head) + max(lipgloss.Width(o.live.ticked), lipgloss.Width(o.live.unticked))
}

func splitQuestion(q string) (title, description string) {
	first, rest, _ := strings.Cut(q, "\n")
	return doctor.Printable(strings.TrimSuffix(first, doctor.TickHint)), printableLines(rest)
}

func printableLines(text string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for at, line := range lines {
		lines[at] = doctor.Printable(line)
	}
	return strings.Join(lines, "\n")
}

func parseOptions(raw []string, width int) []option {
	parsed := make([]option, len(raw))
	unticked := make([]string, len(raw))
	column := 0
	for at, text := range raw {
		label, detail, other := doctor.SplitOption(text)
		parsed[at] = option{label: doctor.Printable(label), detail: doctor.Printable(detail)}
		unticked[at] = doctor.Printable(other)
		if detail != "" {
			column = max(column, lipgloss.Width(parsed[at].label))
		}
	}
	used := map[string]bool{}
	for at, o := range parsed {
		lead := o.label
		if o.detail != "" {
			lead += strings.Repeat(" ", column-lipgloss.Width(o.label)+detailGap)
		}
		if unticked[at] != "" {
			head := shorten(withoutMarkers(lead), width-1)
			room := width - lipgloss.Width(head)
			live := &tickText{marker: firstMarker + rune(at), ticked: fitted(o.detail, room), unticked: fitted(unticked[at], room)}
			parsed[at].live = live
			parsed[at].key = head + string(live.marker)
			continue
		}
		key := shorten(lead+o.detail, width)
		if shown, whole := strings.CutPrefix(key, lead); whole {
			parsed[at].shownDetail = shown
		}
		for used[key] {
			key += " "
		}
		used[key] = true
		parsed[at].key = key
	}
	return parsed
}

func fitted(detail string, room int) string {
	forms := doctor.RowForms(detail)
	for _, form := range forms {
		if lipgloss.Width(form) <= room {
			return form
		}
	}
	return shorten(forms[len(forms)-1], room)
}

func withoutMarkers(text string) string {
	return strings.Map(func(r rune) rune {
		if r >= firstMarker {
			return unicode.ReplacementChar
		}
		return r
	}, text)
}

func labelsOf(options []option, picked []int) string {
	if len(picked) == 0 {
		return "none"
	}
	labels := make([]string, len(picked))
	for i, at := range picked {
		labels[i] = options[at].label
	}
	return strings.Join(labels, ", ")
}

func shorten(text string, width int) string {
	return ansi.Truncate(text, max(width, 1), ellipsis)
}
