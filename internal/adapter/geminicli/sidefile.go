package geminicli

import (
	"path/filepath"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/managed"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

func (ex *exporter) sideFile(rules []library.Item, content []byte, memory string) {
	path := ex.l.in(adapter.SideFileName)
	if reason := adapter.SideFileBlocked(ex.t, ex.l.root, path); reason != "" {
		ex.reportAll(rules, reason)
		return
	}
	route := adapter.AddLine(adapter.SideFileName, "context.fileName in "+adapter.HomePath(ex.t.Env, ex.l.settings))
	names, listed := contextNames(object(ex.existing, contextKey)[fileNameKey], filepath.Base(memory))
	if _, blocked := adapter.Unwritable(ex.t, ex.l.root, ex.l.settings); blocked || !listed {
		ex.reportAll(rules, route)
		return
	}
	ids := idsOf(rules)
	units := []plan.Unit{{Path: path, Kind: manifest.UnitFile, Content: managed.WithNotice(content), Items: ids, StandsIn: memory}}
	for _, name := range names {
		key, err := adapter.ElementKey(contextPointer, "", name)
		if err != nil {
			ex.reportAll(rules, err.Error())
			return
		}
		value, err := marshal(name)
		if err != nil {
			ex.reportAll(rules, err.Error())
			return
		}
		units = append(units, plan.Unit{Path: ex.l.settings, Kind: manifest.UnitJSONElement, Key: key, Content: value, Items: ids, StandsIn: memory})
	}
	for _, u := range units {
		ex.add(u)
	}
}

func contextNames(value any, memory string) ([]string, bool) {
	switch typed := value.(type) {
	case nil:
	case []any:
		for _, entry := range typed {
			if _, ok := entry.(string); !ok {
				return nil, false
			}
		}
	default:
		return nil, false
	}
	return []string{memory, adapter.SideFileName}, true
}

func (ex *exporter) reportAll(rules []library.Item, reason string) {
	for _, it := range rules {
		ex.report(it, reason)
	}
}
