package doctor

import (
	"fmt"
	"strings"
)

type SummaryView struct {
	Title string
	Only  string
	Lead  string
	Grid  AgentGrid
	Gains []string
	Kept  string
	Rows  []SummaryRow
	Notes []string
	Also  []string
}

type SummaryRow struct {
	Group Group
	Value string
}

func summaryView(c *firstRunChoices) SummaryView {
	counts := countSummary(c)
	v := SummaryView{Title: strings.TrimSuffix(summaryTitle, ":"), Also: []string{alsoSetUp, alsoBackedUp}}
	row := func(g Group, value string) { v.Rows = append(v.Rows, SummaryRow{Group: g, Value: value}) }
	if len(c.tools) == 1 {
		v.Only = fmt.Sprintf("Only %s was found, so nothing is shared yet.", agentName(c.tools[0]))
	} else {
		v.Grid = agentGrid(c)
	}
	switch {
	case v.Grid.anyGains() || v.Grid.anyCannot():
		v.Lead, v.Gains = leadLine(c), gainsLines(c)
	case len(v.Grid.Kinds) > 0 && counts.shared.total() > 0:
		v.Lead, v.Gains = leadLine(c), []string{alreadyShared}
	}
	switch {
	case len(v.Grid.Kinds) > 0:
		v.Kept = counts.kept.String()
	default:
		if v.Only == "" {
			row(GroupShared, orNothing(counts.shared.String()))
		}
		if counts.kept.total() > 0 {
			row(GroupKept, counts.kept.String())
		}
	}
	if n := counts.different.total(); n > 0 {
		row(GroupDifferent, fmt.Sprintf("%s, %s replaces the others", counted(n, "item"), winnerPhrase(c)))
	}
	if c.leftAlone > 0 {
		row(GroupLeftAlone, counted(c.leftAlone, "item")+" in files managed elsewhere (symlinks)")
	}
	v.Notes, _ = summaryNotes(c)
	return v
}
