package opencode

import (
	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
)

type serverDefinition struct {
	effective, earlier mcpEntry
	shared             bool
}

func serverDefinitions(documents []document, written string) map[string]serverDefinition {
	found := map[string]serverDefinition{}
	for _, doc := range documents {
		entries, _ := documentServers(doc)
		for name, entry := range entries {
			d := found[name]
			d.effective = entry
			if doc.path != written {
				d.shared = true
				d.earlier = entry
			}
			found[name] = d
		}
	}
	return found
}

func (ex *exporter) reportProvided(it library.Item, defined serverDefinition, content []byte, complete bool) {
	effective := defined.effective
	same := complete && sameJSON(content, effective.fields)
	u := adapter.Unsupported{ItemID: it.ID, Name: it.Name, Tool: tool}
	inWritten := effective.path == ex.l.at(jsoncName)
	if inWritten && !sameFields(effective.fields, defined.earlier.fields) {
		u.Overrides = defined.earlier.path
		u.OverridesMatch = complete && sameJSON(content, defined.earlier.fields)
		u.OverridesHash = definitionHash(defined.earlier.fields)
	}
	switch {
	case inWritten && same && u.Overrides == "":
		u.Reason = adapter.ProvidedBy(defined.earlier.path)
	case same && u.Overrides != "":
		u.Reason = adapter.ProvidedOver(effective.path, u.Overrides)
	case same:
		u.Reason = adapter.ProvidedBy(effective.path)
	default:
		u.Reason = adapter.ShadowConflict(effective.path, tool)
	}
	ex.unsupported = append(ex.unsupported, u)
}

func definitionHash(fields map[string]any) string {
	encoded, err := marshal(plain(fields))
	if err != nil {
		return ""
	}
	hash, err := manifest.Hash(manifest.UnitJSON, encoded)
	if err != nil {
		return ""
	}
	return hash
}

func sameFields(a, b map[string]any) bool {
	encoded, err := marshal(plain(a))
	return err == nil && sameJSON(encoded, b)
}

func sameJSON(content []byte, fields map[string]any) bool {
	encoded, err := marshal(plain(fields))
	return err == nil && adapter.SameServer(content, encoded)
}
