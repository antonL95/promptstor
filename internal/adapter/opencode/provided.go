package opencode

import (
	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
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

func serversIn(documents []document, written string) map[string]mcpEntry {
	for _, doc := range documents {
		if doc.path == written {
			entries, _ := documentServers(doc)
			return entries
		}
	}
	return nil
}

func (ex *exporter) reportProvided(it library.Item, other mcpEntry, content []byte, complete bool) {
	switch own, held := ex.written[it.Name]; {
	case !complete || !sameJSON(content, other.fields):
		ex.report(it, adapter.ShadowConflict(other.path, tool))
	case held && !sameJSON(content, own.fields):
		ex.report(it, adapter.ShadowConflict(own.path, tool))
	default:
		ex.report(it, adapter.ProvidedBy(other.path))
	}
}

func sameJSON(content []byte, fields map[string]any) bool {
	encoded, err := marshal(plain(fields))
	return err == nil && adapter.SameServer(content, encoded)
}
