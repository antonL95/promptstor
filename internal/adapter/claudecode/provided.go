package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
)

func (ex *exporter) localServers() (string, map[string]json.RawMessage) {
	if ex.t.Scope != adapter.ScopeProject {
		return "", nil
	}
	path := filepath.Join(ex.t.Env.Home, stateName)
	if ex.local == nil {
		ex.local = map[string]json.RawMessage{}
		var doc serversDoc
		if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &doc) == nil {
			if servers := doc.Projects[ex.t.ProjectRoot].Servers; servers != nil {
				ex.local = servers
			}
		}
	}
	return path, ex.local
}

func (ex *exporter) providedLocally(it library.Item, content []byte) bool {
	path, servers := ex.localServers()
	raw, found := servers[it.Name]
	if !found {
		return false
	}
	want, err := manifest.Hash(manifest.UnitJSON, content)
	have, otherErr := manifest.Hash(manifest.UnitJSON, raw)
	if err == nil && otherErr == nil && want == have {
		ex.report(it, adapter.ProvidedBy(path))
		return true
	}
	ex.report(it, adapter.ShadowConflict(path, tool))
	return true
}
