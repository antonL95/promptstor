package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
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
			keys := []string{ex.t.ProjectRoot}
			if resolved, err := filepath.EvalSymlinks(ex.t.ProjectRoot); err == nil && resolved != ex.t.ProjectRoot {
				keys = append(keys, resolved)
			}
			for _, key := range keys {
				if servers := doc.Projects[key].Servers; servers != nil {
					ex.local = servers
					break
				}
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
	if adapter.SameServer(content, raw) {
		ex.report(it, adapter.ProvidedBy(path))
		return true
	}
	ex.report(it, adapter.ShadowConflict(path, tool))
	return true
}
