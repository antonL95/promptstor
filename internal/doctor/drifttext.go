package doctor

import (
	"fmt"
	"slices"
	"strings"
)

const (
	plainInSync  = "In sync. " + leadInSync
	plainDrift   = "Drift since the last check:"
	knownHeading = "Known limits (these stay until your setup changes):"
)

var driftRowPrefixes = map[DriftGroup]string{
	DriftDecide:    "  Decide   ",
	DriftSync:      "  Sync     ",
	DriftFixByHand: "  Fix by hand  ",
}

var enforcedLabels = []string{"deny", "denies", "permission", "permissions", "hook", "hooks"}

func renderDrift(v DriftView) string {
	var out strings.Builder
	head := plainDrift
	switch {
	case v.InSync && v.Lead == leadInSync:
		head = plainInSync
	case v.InSync:
		head = v.Lead
	}
	fmt.Fprintln(&out, head)
	for _, row := range v.Rows {
		if prefix, shown := driftRowPrefixes[row.Group]; shown {
			choice := ""
			if row.Choice != "" {
				choice = fmt.Sprintf(rowChoiceSuffix, row.Choice)
			}
			fmt.Fprintf(&out, "%s%s%s\n", prefix, row.Text, choice)
		}
	}
	if len(v.Known) == 0 {
		return out.String()
	}
	out.WriteString("\n" + knownHeading + "\n")
	agents, phrases := 0, 0
	for _, line := range v.Known {
		agents = max(agents, textColumns(line.Agent))
		phrases = max(phrases, textColumns(KnownPhrase(line)))
	}
	for _, line := range v.Known {
		fmt.Fprintf(&out, "  %s %-*s  ", KnownSign(line.Mark), agents, line.Agent)
		if phrases > 0 {
			fmt.Fprintf(&out, "%-*s  ", phrases, KnownPhrase(line))
		}
		fmt.Fprintf(&out, "%s\n", line.Cause)
	}
	return out.String()
}

func KnownSign(mark KnownMark) string {
	if mark == KnownCannot || mark == KnownPartly {
		return "!"
	}
	return "·"
}

func KnownPhrase(line KnownLine) string {
	switch line.Mark {
	case KnownCannot:
		return "can't use " + line.What
	case KnownPartly:
		verb := "takes "
		if slices.ContainsFunc(strings.Fields(line.What), func(word string) bool {
			return slices.Contains(enforcedLabels, strings.TrimSuffix(word, ","))
		}) {
			verb = "enforces "
		}
		return verb + line.What + " partly"
	default:
		return line.What
	}
}
