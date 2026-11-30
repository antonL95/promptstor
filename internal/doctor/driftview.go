package doctor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
)

const (
	leadInSync      = "Every agent matches the library."
	leadDrift       = "Since the last check"
	leadToDecide    = "In sync, with %s to decide."
	leadLeft        = "In sync, apart from what you chose to leave."
	leadAnswered    = "In sync. Your answers apply when you pick Sync or Save."
	headerFormat    = "%s · library %s · checked just now"
	shortHashLength = 7
)

type DriftView struct {
	Header string
	InSync bool
	Lead   string
	Rows   []DriftRow
	Known  []KnownLine
}

type DriftRow struct {
	Group  DriftGroup
	Text   string
	Choice string
}

type DriftGroup int

const (
	DriftDecide DriftGroup = iota
	DriftSync
	DriftFixByHand
	DriftKnown
)

type KnownLine struct {
	Agent string
	Mark  KnownMark
	What  string
	Cause string
}

type KnownMark int

const (
	KnownCannot KnownMark = iota
	KnownPartly
	KnownElsewhere
	KnownNote
)

type driftSource struct {
	home    string
	agents  int
	library string
	items   map[library.ID]library.Item
	kept    policy.KeptCopies
	changes []plan.FileChange
	choices map[drift.Finding]string
	hidden  map[library.ID]bool
}

func (d *doctor) driftSource(kept policy.KeptCopies) (driftSource, error) {
	personal, _, err := d.e.Library("")
	if err != nil {
		return driftSource{}, err
	}
	merged, _, err := d.e.Library(d.opt.Project)
	if err != nil {
		return driftSource{}, err
	}
	p, err := d.e.Plan(d.opt.Project, plan.Options{})
	if err != nil {
		return driftSource{}, err
	}
	items := map[library.ID]library.Item{}
	for _, it := range merged.Items {
		items[it.ID] = it
	}
	return driftSource{
		home:    d.e.Env.Home,
		agents:  len(d.e.Config.Tools),
		library: personal.Hash(),
		items:   items,
		kept:    kept,
		changes: p.Changes,
		hidden:  p.Hidden,
	}, nil
}

func driftView(r drift.Report, s driftSource) DriftView {
	v := DriftView{
		Header: fmt.Sprintf(headerFormat, counted(s.agents, "agent"), s.library[:min(shortHashLength, len(s.library))]),
		InSync: r.Clean() && (len(s.choices) == 0 || filesToWrite(s.changes) == 0),
		Lead:   leadDrift,
	}
	if v.InSync {
		v.Lead = leadInSync
	}
	var decide, outOfDate, byHand, known []drift.Finding
	for _, f := range r.Findings {
		switch {
		case asksDecision(f, s.kept):
			decide = append(decide, f)
		case f.Kind == drift.KindPending || f.Kind == drift.KindMissing:
			outOfDate = append(outOfDate, f)
		case f.Kind == drift.KindUnenforcedDeny || f.Kind == drift.KindLeftBehind || f.Kind == drift.KindSharedConflict || f.Kind == drift.KindDiffers:
			byHand = append(byHand, f)
		default:
			known = append(known, f)
		}
	}
	if v.InSync && len(decide) > 0 {
		v.Lead = s.openLead(decide)
	}
	for _, f := range decide {
		v.Rows = append(v.Rows, DriftRow{Group: DriftDecide, Text: s.shown(s.decisionText(f)), Choice: s.choices[f]})
	}
	if text := s.syncText(outOfDate); text != "" {
		v.Rows = append(v.Rows, DriftRow{Group: DriftSync, Text: s.shown(text)})
	}
	for _, f := range byHand {
		v.Rows = append(v.Rows, DriftRow{Group: DriftFixByHand, Text: s.shown(s.byHandText(f))})
	}
	v.Known = s.knownLines(known)
	if len(v.Rows) > 0 && len(v.Known) > 0 {
		v.Rows = append(v.Rows, DriftRow{Group: DriftKnown, Text: counted(len(v.Known), "limit")})
	}
	return v
}

func (s driftSource) openLead(decide []drift.Finding) string {
	if open := len(distinctDecisions(unanswered(decide, s.choices), s.kept)); open > 0 {
		return fmt.Sprintf(leadToDecide, counted(open, "thing"))
	}
	acted := func(f drift.Finding) bool { return s.choices[f] != choiceNo && s.choices[f] != handLeave }
	if slices.ContainsFunc(decide, acted) {
		return leadAnswered
	}
	return leadLeft
}

func (s driftSource) shown(text string) string {
	return printable(displayText(s.home, text))
}

func (s driftSource) path(p string) string { return displayPath(s.home, p) }

func (s driftSource) subject(f drift.Finding) string {
	switch {
	case f.Name != "":
		return f.Name
	case s.items[f.Item].Name != "":
		return s.items[f.Item].Name
	}
	return s.location(f)
}

func (s driftSource) location(f drift.Finding) string {
	if f.Key != "" {
		return s.path(f.Path) + " " + f.Key
	}
	return s.path(f.Path)
}

func (s driftSource) editedSubject(f drift.Finding) string {
	for _, c := range s.changes {
		for _, u := range c.Units {
			if u.Path == f.Path && u.Key == f.Key && len(u.Items) > 1 {
				return s.location(f)
			}
		}
		for _, e := range c.Removed {
			if e.Path == f.Path && e.Key == f.Key && len(e.Items) > 1 {
				return s.location(f)
			}
		}
	}
	return s.subject(f)
}

func (s driftSource) blockedItems(path string) []library.ID {
	var ids []library.ID
	for _, c := range s.changes {
		if c.Path != path || c.Blocked == "" {
			continue
		}
		for _, u := range c.Units {
			ids = append(ids, u.Items...)
		}
		for _, e := range c.Removed {
			ids = append(ids, e.Items...)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func (s driftSource) kindLabel(id library.ID) string {
	if it, found := s.items[id]; found {
		return itemKindLabel(it)
	}
	return "item"
}

func toolNames(tools string) string {
	if tools == "" {
		return ""
	}
	names := strings.Split(tools, ",")
	for i, tool := range names {
		names[i] = agentName(tool)
	}
	return strings.Join(names, ", ")
}
