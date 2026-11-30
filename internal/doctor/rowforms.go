package doctor

import (
	"strconv"
	"strings"
)

const (
	flowArrow    = " → "
	staysPrefix  = "stays in "
	staysSuffix  = " only"
	allAgents    = "all agents"
	allAgentsBut = "all agents but "
	keepsOwnOne  = " keeps its own"
	keepOwnMany  = " keep their own"
	ownSeparator = "; "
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
	if names, but := strings.CutPrefix(where, allAgentsBut); but {
		where = allAgentsBut + strconv.Itoa(listed(names))
	}
	if !keeps {
		return where
	}
	if names, one := strings.CutSuffix(own, keepsOwnOne); one {
		return where + ownSeparator + strconv.Itoa(listed(names)) + keepsOwnOne
	}
	names := strings.TrimSuffix(own, keepOwnMany)
	return where + ownSeparator + strconv.Itoa(listed(names)) + keepOwnMany
}
