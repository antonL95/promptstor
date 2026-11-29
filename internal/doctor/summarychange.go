package doctor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/library"
)

const (
	TickHint  = ": Space to tick, Enter when done"
	pickLabel = 24
)

type changeList struct {
	title string
	holds func(*choice) bool
}

func ofKind(kind library.Kind) func(*choice) bool {
	return func(ch *choice) bool { return ch.cand.it.Kind == kind }
}

var changeLists = []changeList{
	{"Rules", ofKind(library.KindRule)},
	{"Skills", ofKind(library.KindSkill)},
	{"Commands", ofKind(library.KindCommand)},
	{"Subagents", ofKind(library.KindSubagent)},
	{"Denies", func(ch *choice) bool { return isDeny(ch.cand.it) }},
	{"MCP servers", ofKind(library.KindMCP)},
	{"Hooks", ofKind(library.KindHook)},
}

func changeable(ch *choice) bool {
	return slices.ContainsFunc(changeLists, func(l changeList) bool { return l.holds(ch) })
}

func (d *doctor) change(s *firstRunState) error {
	if err := d.changeAgents(s); err != nil {
		return err
	}
	for _, list := range changeLists {
		var items []*choice
		for _, ch := range s.choices.items {
			if list.holds(ch) {
				items = append(items, ch)
			}
		}
		if len(items) == 0 {
			continue
		}
		if err := d.changeList(s, list.title, items); err != nil {
			return err
		}
	}
	return d.resettle(s)
}

func (d *doctor) changeAgents(s *firstRunState) error {
	agents := slices.DeleteFunc(union(installedTools(s.found), s.selected), func(tool string) bool { return tool == s.primary })
	if len(agents) == 0 {
		return nil
	}
	labels := make([]string, len(agents))
	var ticked []int
	for at, tool := range agents {
		labels[at] = agentName(tool)
		if slices.Contains(s.selected, tool) {
			ticked = append(ticked, at)
		}
	}
	title := fmt.Sprintf("Agents%s\n  %s (primary), always synced", TickHint, agentName(s.primary))
	picked, err := d.p.MultiSelect(title, labels, ticked)
	if err != nil {
		return err
	}
	tools := []string{s.primary}
	for _, at := range picked {
		tools = append(tools, agents[at])
	}
	tools = union(nil, tools)
	if slices.Equal(tools, s.selected) {
		return nil
	}
	s.selected = tools
	return d.resettle(s)
}

func (d *doctor) changeList(s *firstRunState, title string, items []*choice) error {
	width := 0
	for _, ch := range items {
		width = max(width, min(textColumns(printable(ch.cand.it.Name)), pickLabel))
	}
	labels := make([]string, len(items))
	var ticked []int
	for at, ch := range items {
		name := truncate(ch.cand.it.Name, width)
		labels[at] = fmt.Sprintf("%s%s  %s", name, strings.Repeat(" ", width-textColumns(name)), whereItGoes(ch, s.choices))
		if ch.shared() {
			ticked = append(ticked, at)
		}
	}
	picked, err := d.p.MultiSelect(title+TickHint, labels, ticked)
	if err != nil {
		return err
	}
	if s.share == nil {
		s.share = map[string]bool{}
	}
	picked = onePerName(items, picked)
	for at, ch := range items {
		if share := slices.Contains(picked, at); share != ch.shared() {
			s.share[ch.key] = share
		}
	}
	return nil
}

func onePerName(items []*choice, picked []int) []int {
	chosen := map[string]int{}
	for _, at := range picked {
		ch := items[at]
		if !perTool(ch.cand.it.Kind) {
			continue
		}
		name := versionName(ch)
		if before, found := chosen[name]; !found || (items[before].shared() && !ch.shared()) {
			chosen[name] = at
		}
	}
	return slices.DeleteFunc(slices.Clone(picked), func(at int) bool {
		winner, found := chosen[versionName(items[at])]
		return perTool(items[at].cand.it.Kind) && found && winner != at
	})
}

func whereItGoes(ch *choice, c *firstRunChoices) string {
	if !ch.shared() {
		return agentList(ch.reach) + " only"
	}
	where := "all agents"
	if len(ch.unsupported) > 0 {
		where = "all agents but " + agentList(ch.unsupported)
	}
	if len(ch.versions) == 1 && ch.winner != c.primary {
		where += " (from " + agentName(ch.winner) + ")"
	}
	switch own := keepingOwn(ch); len(own) {
	case 0:
		return where
	case 1:
		return where + "; " + agentList(own) + " keeps its own"
	default:
		return where + "; " + agentList(own) + " keep their own"
	}
}

func agentList(tools []string) string {
	names := make([]string, len(tools))
	for at, tool := range tools {
		names[at] = agentName(tool)
	}
	return joinNames(names)
}
