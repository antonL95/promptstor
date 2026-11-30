package doctor

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/library"
)

const (
	TickHint   = ": Space to tick, Enter when done"
	changeHint = "Ticked items go to every agent. Unticked ones stay where they are."
	pickLabel  = 24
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
	asTicked, err := d.asTicked(s, s.choices.items)
	if err != nil {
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
		if err := d.changeList(s, list.title, items, asTicked); err != nil {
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

func (d *doctor) changeList(s *firstRunState, title string, items []*choice, asTicked map[string]*choice) error {
	labels := make([]string, len(items))
	var ticked []int
	for at, ch := range items {
		holders := s.choices.holders(ch)
		form, previewed := asTicked[ch.key]
		if !previewed {
			form = ch
		}
		labels[at] = strings.Join([]string{
			truncate(ch.cand.it.Name, pickLabel),
			tickedText(holders, gridColumns(s.choices), form),
			staysPrefix + agentList(holders) + staysSuffix,
		}, DetailSep)
		if ch.shared() {
			ticked = append(ticked, at)
		}
	}
	picked, err := d.p.MultiSelect(title+TickHint+"\n"+changeHint, labels, ticked)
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

func (d *doctor) asTicked(s *firstRunState, items []*choice) (map[string]*choice, error) {
	forms := map[string]*choice{}
	var rounds [][]*choice
	versions := map[string]int{}
	for _, ch := range items {
		if ch.shared() || !changeable(ch) {
			continue
		}
		round := 0
		if perTool(ch.cand.it.Kind) {
			round = versions[versionName(ch)]
			versions[versionName(ch)]++
		}
		if round == len(rounds) {
			rounds = append(rounds, nil)
		}
		rounds[round] = append(rounds[round], ch)
	}
	for _, round := range rounds {
		trial := *s
		trial.share = map[string]bool{}
		maps.Copy(trial.share, s.share)
		for _, ch := range round {
			for _, other := range s.choices.items {
				if perTool(other.cand.it.Kind) && versionName(other) == versionName(ch) {
					trial.share[other.key] = false
				}
			}
			trial.share[ch.key] = true
		}
		var decided *firstRunChoices
		if err := d.quietly(func() (err error) {
			decided, err = d.decide(&trial)
			return err
		}); err != nil {
			return nil, err
		}
		for _, ch := range round {
			if found := slices.IndexFunc(decided.items, func(other *choice) bool { return other.key == ch.key }); found >= 0 {
				forms[ch.key] = decided.items[found]
			}
		}
	}
	return forms, nil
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

func tickedText(holders, columns []string, ch *choice) string {
	if len(columns) == 1 {
		return agentList(columns) + staysSuffix
	}
	from, to := flowOfRow(holders, columns, ch)
	return agentList(from) + flowArrow + to
}

func flowOfRow(holders, columns []string, ch *choice) (from []string, to string) {
	if ch.group == GroupDifferent {
		holders = []string{ch.winner}
	}
	unsupported := slices.DeleteFunc(slices.Clone(columns), func(tool string) bool { return !slices.Contains(ch.unsupported, tool) })
	keepers := keepingOwn(ch)
	keeps := func(tool string) bool { return slices.Contains(keepers, tool) }
	others := slices.DeleteFunc(slices.Clone(holders), keeps)
	if !keeps(ch.winner) && len(others) > 0 {
		return others, whereItGoes(allAgents, unsupported, keepers)
	}
	from = slices.DeleteFunc(slices.Clone(holders), func(tool string) bool { return !keeps(tool) })
	if len(from) == 0 {
		from = holders
	}
	everyone := allOtherAgents
	if len(from) == len(columns) {
		everyone = allAgents
	}
	elsewhere := slices.DeleteFunc(keepers, func(tool string) bool { return slices.Contains(from, tool) })
	return from, whereItGoes(everyone, unsupported, elsewhere)
}

func whereItGoes(everyone string, unsupported, own []string) string {
	where := everyone
	if len(unsupported) > 0 {
		where += butSeparator + agentList(unsupported)
	}
	switch len(own) {
	case 0:
		return where
	case 1:
		return where + ownSeparator + agentList(own) + keepsOwnOne
	default:
		return where + ownSeparator + agentList(own) + keepOwnMany
	}
}

func agentList(tools []string) string {
	names := make([]string, len(tools))
	for at, tool := range tools {
		names[at] = agentName(tool)
	}
	return joinNames(names)
}
