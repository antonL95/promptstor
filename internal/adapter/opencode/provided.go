package opencode

import (
	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
)

func serversElsewhere(documents []document, written string) map[string]mcpEntry {
	found := map[string]mcpEntry{}
	for _, doc := range documents {
		if doc.path == written {
			continue
		}
		entries, _ := documentServers(doc)
		for name, entry := range entries {
			found[name] = entry
		}
	}
	return found
}

func (ex *exporter) reportProvided(it library.Item, other mcpEntry, content []byte, complete bool) {
	if complete && sameJSON(content, other.fields) {
		ex.report(it, adapter.ProvidedBy(other.path))
		return
	}
	ex.report(it, adapter.ShadowConflict(other.path, tool))
}

func sameJSON(content []byte, fields map[string]any) bool {
	encoded, err := marshal(plain(fields))
	if err != nil {
		return false
	}
	want, err := manifest.Hash(manifest.UnitJSON, content)
	if err != nil {
		return false
	}
	have, err := manifest.Hash(manifest.UnitJSON, encoded)
	return err == nil && want == have
}
