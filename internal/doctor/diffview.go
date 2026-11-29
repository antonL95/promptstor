package doctor

import "strings"

const (
	opSame    = ' '
	opAdded   = '+'
	opRemoved = '-'
)

type DiffView struct {
	Kind     string
	Name     string
	Versions []DiffVersion
	Chosen   int
}

type DiffVersion struct {
	Agent   string
	Primary bool
	Lines   []DiffLine
}

type DiffLine struct {
	Op   byte
	Text string
}

func (v DiffView) OwnLines(at int) []string {
	header := v.Versions[at].Agent + ": "
	for other, version := range v.Versions {
		if other == at {
			continue
		}
		if own := sectionLines(version.Lines, opRemoved, func(title string) bool { return strings.HasPrefix(title, header) }); len(own) > 0 {
			return own
		}
	}
	first := true
	return sectionLines(v.Versions[at].Lines, opAdded, func(string) bool {
		wanted := first
		first = false
		return wanted
	})
}

func sectionLines(lines []DiffLine, op byte, wanted func(title string) bool) []string {
	var found []string
	within := false
	for _, line := range lines {
		switch {
		case line.Op == opSame:
			within = wanted(line.Text)
		case within && line.Op == op:
			found = append(found, line.Text)
		}
	}
	return found
}

func diffView(ch *choice, holders []string, row PickRow, primary string) DiffView {
	v := DiffView{Kind: itemLabel(ch), Name: row.Label, Chosen: row.Chosen}
	for at, tool := range holders {
		v.Versions = append(v.Versions, DiffVersion{Agent: row.Options[at], Primary: tool == primary, Lines: diffLinesOf(row.Details[at])})
	}
	return v
}

func diffLinesOf(detail string) []DiffLine {
	var lines []DiffLine
	for line := range strings.Lines(detail) {
		line = strings.TrimRight(line, "\r\n")
		if line != "" && (line[0] == opAdded || line[0] == opRemoved) {
			lines = append(lines, DiffLine{Op: line[0], Text: line[1:]})
			continue
		}
		lines = append(lines, DiffLine{Op: opSame, Text: line})
	}
	return lines
}
