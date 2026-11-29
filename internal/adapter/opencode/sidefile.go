package opencode

import (
	"path/filepath"
	"slices"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/managed"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

const (
	instructionsKey     = "instructions"
	instructionsPointer = "/" + instructionsKey
)

func (ex *exporter) sideFile(rules []library.Item, ids []library.ID, content []byte) {
	path := ex.l.at(adapter.SideFileName)
	if reason := adapter.SideFileBlocked(ex.t, ex.l.root, path); reason != "" {
		ex.reportAll(rules, reason)
		return
	}
	local := ex.l.at(jsoncName)
	entry := adapter.HomePath(ex.t.Env, path)
	elsewhere, here, writable := ex.instructionListed(path, local)
	_, blocked := adapter.Unwritable(ex.t, ex.l.root, local)
	listed := elsewhere || (blocked && here)
	if !listed && (blocked || !writable) {
		ex.reportAll(rules, adapter.AddLine(entry, instructionsKey+" in "+adapter.HomePath(ex.t.Env, local)))
		return
	}
	standsIn := ex.l.at(instructionsName)
	units := []plan.Unit{{Path: path, Kind: manifest.UnitFile, Content: managed.WithNotice(content), Items: ids, StandsIn: standsIn}}
	if !listed {
		key, err := adapter.ElementKey(instructionsPointer, "", entry)
		if err != nil {
			ex.reportAll(rules, err.Error())
			return
		}
		value, err := marshal(entry)
		if err != nil {
			ex.reportAll(rules, err.Error())
			return
		}
		units = append(units, plan.Unit{Path: local, Kind: manifest.UnitJSONElement, Key: key, Content: value, Items: ids, StandsIn: standsIn})
	}
	for _, u := range units {
		ex.add(u)
	}
}

func (ex *exporter) instructionListed(path, local string) (elsewhere, here, writable bool) {
	writable = !exists(local)
	for _, d := range ex.documents {
		value, present := d.fields[instructionsKey]
		entries, isList := value.([]any)
		listed := slices.ContainsFunc(entries, func(entry any) bool {
			source, ok := entry.(string)
			return ok && filepath.Clean(ex.t.Env.Expand(source)) == path
		})
		if d.path == local {
			writable = !present || isList
			here = here || listed
			continue
		}
		elsewhere = elsewhere || listed
	}
	return elsewhere, here, writable
}

func (ex *exporter) reportAll(rules []library.Item, reason string) {
	for _, it := range rules {
		ex.report(it, reason)
	}
}
