package doctor

import "strings"

const (
	flowArrow      = " → "
	staysPrefix    = "stays in "
	staysSuffix    = " only"
	allAgents      = "all agents"
	allOtherAgents = "all other agents"
	butSeparator   = " but "
	keepsOwnOne    = " keeps its own"
	keepOwnMany    = " keep their own"
	ownSeparator   = "; "
)

func RowForms(detail string) []string {
	if holders, destination, found := strings.Cut(detail, flowArrow); found {
		count := agentCount(holders)
		arrow := strings.TrimLeft(flowArrow, " ")
		short := compactDestination(destination)
		return []string{
			detail,
			count + flowArrow + destination,
			arrow + destination,
			count + flowArrow + short,
			arrow + short,
		}
	}
	if rest, stays := strings.CutPrefix(detail, staysPrefix); stays {
		if holders, only := strings.CutSuffix(rest, staysSuffix); only {
			return []string{detail, staysPrefix + agentCount(holders) + staysSuffix}
		}
	}
	return []string{detail}
}

func listed(names string) int {
	return len(strings.Split(strings.ReplaceAll(names, " and ", ", "), ", "))
}

func agentCount(names string) string { return counted(listed(names), "agent") }

func compactDestination(destination string) string {
	where, own, keeps := strings.Cut(destination, ownSeparator)
	if everyone, names, but := strings.Cut(where, butSeparator); but {
		where = "all" + butSeparator + excludedCount(everyone, listed(names))
	}
	if !keeps {
		return where
	}
	if names, one := strings.CutSuffix(own, keepsOwnOne); one {
		return where + ownSeparator + agentCount(names) + keepsOwnOne
	}
	return where + ownSeparator + agentCount(strings.TrimSuffix(own, keepOwnMany)) + keepOwnMany
}

func excludedCount(everyone string, excluded int) string {
	if everyone == allOtherAgents {
		return counted(excluded, "other agent")
	}
	return counted(excluded, "agent")
}
