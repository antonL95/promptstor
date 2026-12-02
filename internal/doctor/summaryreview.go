package doctor

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/preview"
)

const (
	questionReview  = "Review the differences: the chosen version replaces the others"
	reviewDiffLines = 10
)

func (d *doctor) reviewDifferences(s *firstRunState) error {
	diffs := differences(s.choices)
	rows := make([]PickRow, len(diffs))
	holders := make([][]string, len(diffs))
	sections := make([][][]versionSection, len(diffs))
	for i, ch := range diffs {
		holders[i] = slices.Sorted(maps.Keys(ch.versions))
		row := PickRow{Label: ch.cand.it.Name, Chosen: slices.Index(holders[i], ch.winner)}
		for _, tool := range holders[i] {
			compared, err := d.versionSections(ch, tool, holders[i])
			if err != nil {
				return err
			}
			sections[i] = append(sections[i], compared)
			row.Options = append(row.Options, agentName(tool))
			row.Details = append(row.Details, sectionsDetail(compared))
		}
		rows[i] = row
	}
	picked, err := d.askVersions(diffs, holders, rows, sections, s.choices.primary)
	if err != nil {
		return err
	}
	if s.winners == nil {
		s.winners = map[string]string{}
	}
	for i, ch := range diffs {
		if i < len(picked) && picked[i] >= 0 && picked[i] < len(holders[i]) {
			s.winners[ch.key] = holders[i][picked[i]]
		}
	}
	return d.resettle(s)
}

func (d *doctor) askVersions(diffs []*choice, holders [][]string, rows []PickRow, sections [][][]versionSection, primary string) ([]int, error) {
	p, found := d.presenter()
	if !found {
		return d.p.Pick(questionReview, rows)
	}
	views := make([]DiffView, len(diffs))
	for at, ch := range diffs {
		views[at] = diffView(ch, holders[at], rows[at], primary, sections[at])
	}
	return p.Review(views)
}

type versionSection struct {
	tool    string
	changed []string
}

func (d *doctor) versionSections(ch *choice, winner string, holders []string) ([]versionSection, error) {
	chosen := ch.versions[winner]
	chosen.ID = ch.cand.it.ID
	c := &candidate{it: chosen, tool: winner, target: ch.cand.target}
	seen := map[string]bool{}
	var sections []versionSection
	for _, tool := range holders {
		held := ch.versions[tool]
		if tool == winner || held.Source == chosen.Source || seen[held.Source] {
			continue
		}
		seen[held.Source] = true
		changed, onDisk, err := d.losingFileDiff(c, tool, held.Source)
		if err != nil {
			return nil, err
		}
		if !onDisk {
			changed = changedLines(preview.UnifiedDiff(held.Source, []byte(held.Body), []byte(chosen.Body)))
		}
		if len(changed) > 0 {
			sections = append(sections, versionSection{tool: tool, changed: changed})
		}
	}
	return sections, nil
}

func sectionsDetail(sections []versionSection) string {
	var lines []string
	for _, section := range sections {
		lines = append(lines, fmt.Sprintf("%s: %s differ", agentName(section.tool), counted(len(section.changed), "line")))
		lines = append(lines, section.changed...)
	}
	lines = lines[:min(len(lines), reviewDiffLines)]
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func (d *doctor) losingFileDiff(c *candidate, tool, source string) ([]string, bool, error) {
	if !d.supports(tool, c.it.Kind) {
		return nil, false, nil
	}
	units, _, err := d.exportFor(c, tool)
	if err != nil {
		return nil, false, err
	}
	var changed []string
	onDisk := false
	for _, u := range sameFiles(units, source) {
		current, err := os.ReadFile(u.Path)
		if err != nil {
			continue
		}
		onDisk = true
		if !bytes.Equal(current, u.Content) {
			changed = append(changed, changedLines(preview.UnifiedDiff(u.Path, current, u.Content))...)
		}
	}
	return changed, onDisk, nil
}

func changedLines(diff string) []string {
	var changed []string
	inHunk := false
	for line := range strings.Lines(diff) {
		line = strings.TrimRight(line, "\n")
		if strings.HasPrefix(line, "@@") {
			inHunk = true
			continue
		}
		if inHunk && (strings.HasPrefix(line, "-") || strings.HasPrefix(line, "+")) {
			changed = append(changed, line)
		}
	}
	return changed
}
