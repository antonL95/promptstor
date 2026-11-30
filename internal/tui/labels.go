package tui

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	detailGap = 3
	ellipsis  = "…"
	uncut     = math.MaxInt32
)

type option struct{ key, label, detail, shownDetail string }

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
	column := 0
	for at, text := range raw {
		label, detail, _ := strings.Cut(text, doctor.DetailSep)
		parsed[at] = option{label: doctor.Printable(label), detail: doctor.Printable(detail)}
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
