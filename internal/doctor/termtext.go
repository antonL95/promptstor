package doctor

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	fallbackCols = 80
	fallbackRows = 24
	ellipsis     = "…"
)

func Printable(s string) string { return printable(s) }

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, s)
}

func columns(r rune) int {
	if r < 0x1100 || (r >= 0x2000 && r <= 0x206f) {
		return 1
	}
	return 2
}

func textColumns(s string) int {
	total := 0
	for _, r := range s {
		total += columns(r)
	}
	return total
}

func fitting(s string, width int) int {
	used := 0
	for at, r := range s {
		used += columns(r)
		if used > width {
			return at
		}
	}
	return len(s)
}

func truncate(s string, width int) string {
	s = printable(s)
	if textColumns(s) <= width {
		return s
	}
	return s[:fitting(s, width-textColumns(ellipsis))] + ellipsis
}

func wrap(text string, width int) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		lines = append(lines, wrapLine(printable(line), width)...)
	}
	return lines
}

func wrapLine(line string, width int) []string {
	indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
	if len(indent) > width/2 {
		indent = ""
	}
	var lines []string
	for textColumns(line) > width {
		end := fitting(line, width)
		if end == 0 {
			_, end = utf8.DecodeRuneInString(line)
		}
		if end == len(line) {
			break
		}
		if space := strings.LastIndex(line[:end+1], " "); space > len(indent) {
			end = space
		}
		lines = append(lines, strings.TrimRight(line[:end], " "))
		line = indent + strings.TrimLeft(line[end:], " ")
	}
	return append(lines, line)
}
