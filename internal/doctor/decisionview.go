package doctor

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/tailscale/hujson"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/preview"
	"github.com/antonL95/promptstor/internal/secrets"
)

const (
	decisionPosition  = "%d of %d"
	titleHandEdit     = "%s was edited by hand"
	titleSeveralEdit  = "Your %s in %s were edited by hand"
	NotInThisSync     = "(not part of this sync)"
	detailAckYes      = "Yes accepts that, and %s gets only what it can express."
	titleAck          = "%s needs your OK for the %s %s"
	titleGrant        = "Add the runtime grant %s to the library?"
	titleRemoveCopy   = "Remove PromptStor's copy of %s?"
	titleStopManaging = "Stop managing %s?"
	whereFormat       = "in %s, %s"
	detailRemoveCopy  = "It overrides a different version that %s loads first, and a snapshot is taken before it is removed."
	detailStopManage  = "The text stays and keeps overriding %s."
	otherDefinition   = "the other definition"
	questionNow       = "What should happen?"
	secretHidden      = "(secret, not shown)"
	removedNote       = "removed from the library"
	LabelLibrary      = "library"
	LabelEdit         = "your edit"
	answerYes         = "Yes"
	answerNo          = "No"
)

var yesNoOptions = []string{answerYes, answerNo}

type DecisionView struct {
	Position string
	Title    string
	Where    string
	Library  string
	Edit     string
	Removed  bool
	Held     bool
	Detail   string
}

func (v DecisionView) Lines() []DiffLine {
	var lines []DiffLine
	for _, edit := range preview.Edits(terminated(v.Library), terminated(v.Edit)) {
		lines = append(lines, DiffLine{Op: edit.Op, Text: strings.TrimSuffix(edit.Line, "\n")})
	}
	return lines
}

func terminated(text string) []byte {
	if text == "" {
		return nil
	}
	return []byte(text + "\n")
}

type asking struct {
	source   driftSource
	position string
}

func positionOf(at, total int) string { return fmt.Sprintf(decisionPosition, at, total) }

func (a asking) view(title, where, detail string) DecisionView {
	return DecisionView{
		Position: a.position,
		Title:    a.source.shown(title),
		Where:    a.source.shown(where),
		Detail:   a.source.shown(detail),
	}
}

func (s driftSource) placed(path, tools string) string {
	if path == "" {
		return ""
	}
	return fmt.Sprintf(whereFormat, path, toolNames(tools))
}

func (a asking) handEdit(f drift.Finding, items []library.ID) DecisionView {
	s := a.source
	detail := f.Detail
	if strings.Contains(detail, drift.DetailHandEdit) {
		detail = ""
	}
	if len(items) > 1 {
		return a.view(fmt.Sprintf(titleSeveralEdit, s.pluralLabel(items), s.location(f)), toolNames(f.Tool), detail)
	}
	return a.view(fmt.Sprintf(titleHandEdit, s.subject(f)), s.placed(s.location(f), f.Tool), detail)
}

func (s driftSource) pluralLabel(ids []library.ID) string {
	label := s.kindLabel(ids[0])
	if slices.ContainsFunc(ids, func(id library.ID) bool { return s.kindLabel(id) != label }) {
		label = "item"
	}
	_, plural, _ := strings.Cut(counted(len(ids), label), " ")
	return plural
}

func (d *doctor) handEditView(f drift.Finding, a asking) DecisionView {
	unit, planned := a.source.editedUnit(f)
	readable := planned
	if !planned {
		unit, readable = d.heldUnit(f)
	}
	v := a.handEdit(f, unit.items)
	if !readable {
		return v
	}
	inLibrary, onDisk, err := a.source.editTexts(f, unit)
	if err != nil {
		return v
	}
	v.Library, v.Edit, v.Removed, v.Held = inLibrary, onDisk, f.Removal, !planned && !f.Removal
	return v
}

func (d *doctor) heldUnit(f drift.Finding) (editedUnit, bool) {
	entry, err := d.ownedEntry(f)
	if err != nil {
		return editedUnit{}, false
	}
	unit := editedUnit{kind: entry.Unit, items: entry.Items, secret: entry.Secret}
	found, err := fsx.Inspect(entry.Path)
	if err != nil || !found.Exists || found.IsLink || !found.Mode.IsRegular() {
		return unit, false
	}
	data, err := os.ReadFile(entry.Path)
	if err != nil {
		return unit, false
	}
	unit.change = plan.FileChange{Path: entry.Path, Before: data, Exists: true}
	return unit, true
}

func (a asking) ack(f drift.Finding) DecisionView {
	s := a.source
	where := ""
	if f.Path != "" {
		where = s.placed(s.location(f), f.Tool)
	}
	agents := toolNames(f.Tool)
	detail := fmt.Sprintf(detailAckYes, agents)
	if reason := strings.TrimSuffix(f.Detail, "."); reason != "" {
		detail = reason + ". " + detail
	}
	return a.view(fmt.Sprintf(titleAck, agents, s.kindLabel(f.Item), s.subject(f)), where, detail)
}

func (a asking) grant(f drift.Finding) DecisionView {
	return a.view(fmt.Sprintf(titleGrant, f.Name), a.source.placed(a.source.path(f.Path), f.Tool), "")
}

func (a asking) copyOf(f drift.Finding) DecisionView {
	s := a.source
	where := s.placed(s.path(f.Copy), f.Tool)
	if adapter.AdoptedCopy(f.Detail) {
		overridden := cmp.Or(s.path(f.Overrides), otherDefinition)
		return a.view(fmt.Sprintf(titleStopManaging, f.Name), where, fmt.Sprintf(detailStopManage, overridden))
	}
	return a.view(fmt.Sprintf(titleRemoveCopy, f.Name), where, fmt.Sprintf(detailRemoveCopy, toolNames(f.Tool)))
}

type editedUnit struct {
	change  plan.FileChange
	kind    manifest.UnitKind
	desired []byte
	items   []library.ID
	secret  bool
}

func (s driftSource) editedUnit(f drift.Finding) (editedUnit, bool) {
	for _, c := range s.changes {
		for _, u := range c.Units {
			if !f.Removal && u.Path == f.Path && u.Key == f.Key {
				return editedUnit{change: c, kind: u.Kind, desired: u.Content, items: u.Items, secret: u.Secret}, true
			}
		}
		for _, e := range c.Removed {
			if f.Removal && e.Path == f.Path && e.Key == f.Key {
				return editedUnit{change: c, kind: e.Unit, items: e.Items, secret: e.Secret}, true
			}
		}
	}
	return editedUnit{}, false
}

func (s driftSource) editTexts(f drift.Finding, u editedUnit) (inLibrary, onDisk string, err error) {
	current, found, err := plan.ExtractUnit(u.kind, u.change.Before, f.Key, u.change.Exists)
	if err != nil || !found {
		return "", "", errors.Join(fmt.Errorf("show the hand edit in %s", f.Path), err)
	}
	hidden := u.secret || u.change.Carries(s.hidden) || slices.ContainsFunc(u.items, func(id library.ID) bool { return s.hidden[id] })
	side := func(content []byte) string {
		switch {
		case len(content) == 0:
			return ""
		case hidden || holdsLiteralValue(u.kind, f.Key, content):
			return secretHidden
		}
		return renderedUnit(u.kind, content)
	}
	return side(u.desired), side(current), nil
}

func renderedUnit(kind manifest.UnitKind, content []byte) string {
	if kind == manifest.UnitJSON || kind == manifest.UnitJSONElement {
		content = indentedJSON(content)
	}
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	lines := strings.Split(strings.Trim(text, "\n"), "\n")
	for at, line := range lines {
		lines[at] = printable(strings.TrimRight(line, " \t"))
	}
	return strings.Join(lines, "\n")
}

func indentedJSON(content []byte) []byte {
	standard, err := hujson.Standardize(slices.Clone(content))
	if err != nil {
		return content
	}
	var compact, indented bytes.Buffer
	if json.Compact(&compact, standard) != nil || json.Indent(&indented, compact.Bytes(), "", "  ") != nil {
		return content
	}
	return indented.Bytes()
}

func holdsLiteralValue(kind manifest.UnitKind, key string, content []byte) bool {
	if secrets.TextHoldsLiteral(string(content)) {
		return true
	}
	switch kind {
	case manifest.UnitJSON, manifest.UnitJSONElement:
		standard, err := hujson.Standardize(slices.Clone(content))
		if err != nil {
			return true
		}
		var value any
		if json.Unmarshal(standard, &value) != nil {
			return true
		}
		name := key[strings.LastIndex(key, "/")+1:]
		return secrets.HoldsLiteral(map[string]any{name: value})
	case manifest.UnitTOMLTable:
		var value map[string]any
		return toml.Unmarshal(content, &value) != nil || secrets.HoldsLiteral(value)
	default:
		return false
	}
}

func (d *doctor) ask(v DecisionView, options []string, def int) (int, error) {
	if p, found := d.presenter(); found {
		return p.Decide(v, options, def)
	}
	if !d.opt.Yes && !d.opt.JSON {
		d.w.printf("\n")
	}
	return d.p.Select(d.plainDecision(v), options, def)
}

func (d *doctor) askYesNo(v DecisionView, def bool) (bool, error) {
	preselected := 1
	if def {
		preselected = 0
	}
	at, err := d.ask(v, yesNoOptions, preselected)
	return err == nil && yesNoOptions[at] == answerYes, err
}

func (d *doctor) plainDecision(v DecisionView) string {
	if d.opt.Yes {
		return unattendedDecision(v)
	}
	parts := []string{v.Position + "  " + v.Title}
	if v.Where != "" {
		parts = append(parts, "  "+v.Where)
	}
	if v.Detail != "" {
		parts = append(parts, "  "+v.Detail)
	}
	if v.Library != "" || v.Edit != "" {
		parts = append(parts, plainDiff(v), questionNow)
	}
	return strings.Join(parts, "\n")
}

func unattendedDecision(v DecisionView) string {
	question := v.Title
	if v.Where != "" {
		question += " (" + v.Where + ")"
	}
	if v.Detail != "" {
		question += "; " + v.Detail
	}
	return question
}

func plainDiff(v DecisionView) string {
	from := LabelLibrary
	switch {
	case v.Removed:
		from = removedNote
	case v.Held:
		from = NotInThisSync
	}
	if v.Library == v.Edit {
		return v.Edit
	}
	diff := preview.UnifiedDiff("", terminated(v.Library), terminated(v.Edit))
	_, hunks, _ := strings.Cut(diff, "\n")
	_, hunks, _ = strings.Cut(hunks, "\n")
	return fmt.Sprintf("--- %s\n+++ %s\n%s", from, LabelEdit, strings.TrimRight(hunks, "\n"))
}
