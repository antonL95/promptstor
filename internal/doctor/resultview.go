package doctor

import (
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/engine"
)

const (
	viewGap     = " · "
	viewVia     = "via "
	viewNothing = "nothing shared"
)

type ResultView struct {
	Headline   string
	Agents     []ResultAgent
	TryIt      string
	Snapshot   string
	Problems   []string
	CodexHooks bool
}

type ResultAgent struct {
	Name    string
	Primary bool
	Partial bool
	Got     string
	Note    string
}

func resultView(c *firstRunChoices, synced engine.Plan, snapshot string) ResultView {
	got := received(synced)
	r := shareResult(c, got)
	v := ResultView{
		TryIt:      strings.TrimPrefix(r.tryIt(c, got), resultTryPrefix),
		Snapshot:   snapshot,
		Problems:   problemLines(c, synced),
		CodexHooks: changedCodexHooks(synced),
	}
	someGotNothing := slices.ContainsFunc(c.tools, func(tool string) bool { return !r.agents[tool] })
	if len(c.tools) < 2 || len(r.full(c)) < 2 || someGotNothing {
		v.Headline = doneText(c, r)
	}
	if len(c.tools) > 1 && len(r.counted) == 0 {
		return v
	}
	tools := byPreference(c.tools)
	slices.SortStableFunc(tools, func(a, b string) int { return boolRank(a != c.primary) - boolRank(b != c.primary) })
	for _, tool := range tools {
		v.Agents = append(v.Agents, r.resultAgent(c, synced, got, tool))
	}
	return v
}

func (r sharedResult) resultAgent(c *firstRunChoices, synced engine.Plan, got deliveries, tool string) ResultAgent {
	a := ResultAgent{Name: agentName(tool), Primary: tool == c.primary}
	var notes []string
	if len(c.tools) > 1 {
		switch received := r.got[tool]; {
		case received == nil:
			a.Partial, a.Got = true, viewNothing
		case received.total() < r.kinds.total():
			a.Partial, a.Got = true, r.partOf(received)
		default:
			a.Got = strings.ReplaceAll(received.String(), ", ", viewGap)
		}
	}
	if a.Partial {
		if reason := reasonFor(c, synced, tool, r.lost(got, tool)); reason != "" {
			notes = append(notes, strings.TrimSuffix(reason, "."))
		}
	}
	if paths := sideFilePaths(c, synced, tool); len(paths) > 0 {
		notes = append(notes, viewVia+strings.Join(paths, ", "))
	}
	a.Note = strings.Join(notes, viewGap)
	return a
}

func sideFilePaths(c *firstRunChoices, synced engine.Plan, tool string) []string {
	var paths []string
	for _, side := range sideFiles(synced) {
		if side.tool == tool {
			paths = append(paths, displayPath(c.home, side.path))
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}
