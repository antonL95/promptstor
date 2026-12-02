package doctor

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

const (
	ReadyPromise    = "backed up first · undo with one command"
	readyFormat     = "Ready to sync %s"
	syncedFormat    = "Synced %s."
	syncedNothing   = "No agent files changed."
	syncedInSync    = "Every agent matches the library again."
	changeUnnamed   = "updated"
	changeAdded     = "added"
	changeRemoved   = "removed"
	denyAddedFormat = "+%s"
	unknownItem     = "item"
	RestoreCommand  = "promptstor restore "
)

var changeOrder = []string{changeUnnamed, changeAdded, changeRemoved}

var unitNouns = map[manifest.UnitKind]string{
	manifest.UnitFile:        "file",
	manifest.UnitSection:     "section",
	manifest.UnitJSON:        "setting",
	manifest.UnitJSONElement: "value",
	manifest.UnitTOMLTable:   "setting",
}

type SyncView struct {
	Files []SyncFile
}

type SyncFile struct{ Agent, Dir, Name, Change string }

func (v SyncView) Title() string { return fmt.Sprintf(readyFormat, counted(len(v.Files), "file")) }

type SyncedView struct {
	Count     int
	AllInSync bool
	Snapshot  string
	Notes     []string
}

func (v SyncedView) Headline() string {
	if v.Count == 0 {
		return syncedNothing
	}
	return fmt.Sprintf(syncedFormat, counted(v.Count, "file"))
}

func (v SyncedView) Claim() string {
	if v.AllInSync {
		return syncedInSync
	}
	return ""
}

func syncView(s driftSource, changes []plan.FileChange, recorded manifest.Manifest) SyncView {
	var v SyncView
	for _, c := range changes {
		if !rewrites(c) {
			continue
		}
		words := fileWords{source: s, verbs: map[string]string{}, labels: map[string]string{}}
		for _, u := range c.Units {
			words.unit(c, u, recorded)
		}
		for _, e := range c.Removed {
			words.removedEntry(e)
		}
		v.Files = append(v.Files, SyncFile{
			Agent:  printable(words.agents(c)),
			Dir:    printable(strings.TrimSuffix(s.path(filepath.Dir(c.Path)), "/") + "/"),
			Name:   printable(filepath.Base(c.Path)),
			Change: words.String(),
		})
	}
	slices.SortStableFunc(v.Files, func(a, b SyncFile) int {
		return cmp.Or(cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Dir, b.Dir), cmp.Compare(a.Name, b.Name))
	})
	return v
}

type fileWords struct {
	source       driftSource
	verbs        map[string]string
	labels       map[string]string
	tools        []string
	unattributed bool
}

func (w *fileWords) count(identity, label, verb string) {
	if earlier, seen := w.verbs[identity]; seen && earlier != verb {
		verb = changeUnnamed
	}
	w.verbs[identity], w.labels[identity] = verb, label
}

func (w *fileWords) unit(c plan.FileChange, u plan.Unit, recorded manifest.Manifest) {
	current, found, err := plan.ExtractUnit(u.Kind, c.Before, u.Key, c.Exists)
	found = found && err == nil
	if found && sameUnit(u.Kind, current, u.Content) {
		return
	}
	w.tools = append(w.tools, strings.Split(u.Tool, ",")...)
	entry, owned := recorded.Get(u.Path, u.Kind, u.Key)
	alone := len(u.Items) == 1 && (!owned || len(entry.Items) <= 1)
	for _, id := range u.Items {
		switch {
		case !found || owned && !slices.Contains(entry.Items, id):
			w.count(string(id), w.source.kindLabel(id), changeAdded)
		case alone || w.rewritten(id, current, u.Content):
			w.count(string(id), w.source.kindLabel(id), changeUnnamed)
		case !w.verbatim(id, current, u.Content):
			w.unattributed = true
		}
	}
	if !found || !owned {
		return
	}
	for _, id := range entry.Items {
		if !slices.Contains(u.Items, id) {
			w.count(string(id), w.leavingLabel(id, u.Kind), changeRemoved)
		}
	}
}

func sameUnit(kind manifest.UnitKind, current, desired []byte) bool {
	have, err := manifest.Hash(kind, current)
	if err != nil {
		return false
	}
	want, err := manifest.Hash(kind, desired)
	return err == nil && have == want
}

func (w *fileWords) rewritten(id library.ID, current, desired []byte) bool {
	body := strings.TrimSpace(w.source.items[id].Body)
	return body != "" && strings.Contains(string(desired), body) && !strings.Contains(string(current), body)
}

func (w *fileWords) verbatim(id library.ID, current, desired []byte) bool {
	body := strings.TrimSpace(w.source.items[id].Body)
	return body == "" || strings.Contains(string(current), body) && strings.Contains(string(desired), body)
}

func (w *fileWords) leavingLabel(id library.ID, kind manifest.UnitKind) string {
	if _, found := w.source.items[id]; !found && kind == manifest.UnitSection {
		return "rule"
	}
	return w.source.kindLabel(id)
}

func (w *fileWords) removedEntry(e manifest.Entry) {
	w.tools = append(w.tools, e.Tools()...)
	known := false
	for _, id := range e.Items {
		if _, found := w.source.items[id]; found {
			known = true
			w.count(string(id), w.source.kindLabel(id), changeRemoved)
		}
	}
	switch {
	case known:
	case len(e.Items) > 0 && e.Unit != manifest.UnitSection && e.Unit != manifest.UnitFile:
		for _, id := range e.Items {
			w.count(string(id), unknownItem, changeRemoved)
		}
	default:
		w.count(string(e.Unit)+" "+e.Key, unitNouns[e.Unit], changeRemoved)
	}
}

func (w *fileWords) agents(c plan.FileChange) string {
	tools := w.tools
	if len(tools) == 0 {
		tools = changedTools(c)
	}
	names := map[string]bool{}
	for _, tool := range tools {
		if tool != "" {
			names[agentName(tool)] = true
		}
	}
	return cmp.Or(strings.Join(slices.Sorted(maps.Keys(names)), ", "), labelProject)
}

func (w *fileWords) String() string {
	byVerb := map[string]*kindCount{}
	for _, identity := range slices.Sorted(maps.Keys(w.verbs)) {
		verb := w.verbs[identity]
		if byVerb[verb] == nil {
			byVerb[verb] = &kindCount{}
		}
		byVerb[verb].add(w.labels[identity])
	}
	var parts []string
	for _, verb := range changeOrder {
		counts := byVerb[verb]
		if counts == nil {
			continue
		}
		for _, label := range counts.labels() {
			words := counted(counts.counts[label], label)
			if verb == changeAdded && label == "deny" {
				parts = append(parts, fmt.Sprintf(denyAddedFormat, words))
				continue
			}
			parts = append(parts, words+" "+verb)
		}
	}
	if w.unattributed && byVerb[changeUnnamed] == nil && len(parts) > 0 {
		parts = append(parts, changeUnnamed)
	}
	return cmp.Or(strings.Join(parts, ", "), changeUnnamed)
}

func renderSync(v SyncView) string {
	var out strings.Builder
	fmt.Fprintf(&out, "%s · %s\n", v.Title(), ReadyPromise)
	agents, paths := 0, 0
	for _, f := range v.Files {
		agents = max(agents, textColumns(f.Agent))
		paths = max(paths, textColumns(f.Dir+f.Name))
	}
	for _, f := range v.Files {
		fmt.Fprintf(&out, "  %-*s  %-*s  %s\n", agents, f.Agent, paths, f.Dir+f.Name, f.Change)
	}
	return out.String()
}

func renderSynced(v SyncedView) string {
	var out strings.Builder
	fmt.Fprintf(&out, "✓ %s\n", strings.TrimSpace(v.Headline()+" "+v.Claim()))
	if v.Snapshot != "" {
		fmt.Fprintf(&out, "  UNDO  %s%s\n", RestoreCommand, v.Snapshot)
	}
	for _, note := range v.Notes {
		fmt.Fprintf(&out, "  %s\n", printable(note))
	}
	return out.String()
}
