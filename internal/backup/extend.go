package backup

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/plan"
)

func (s Store) Extend(id string, entries []plan.SnapshotEntry) error {
	snap, err := s.load(id)
	if err != nil {
		return err
	}
	t := taker{store: s, snap: snap, blobs: make(map[string][]byte)}
	for _, entry := range entries {
		if err := t.extend(entry); err != nil {
			return fmt.Errorf("extend snapshot %s with %s: %w", id, entry.Path, err)
		}
	}
	return s.rewrite(&t.snap, t.blobs)
}

func (t *taker) extend(entry plan.SnapshotEntry) error {
	path := filepath.Clean(entry.Path)
	at := slices.IndexFunc(t.snap.Files, func(f SnapFile) bool { return f.Path == path })
	if at < 0 && !slices.Contains(t.snap.Skipped, path) {
		t.snap.Entries = append(t.snap.Entries, entry)
		return t.record(entry)
	}
	if at < 0 || t.snap.Files[at].Keys == nil {
		return nil
	}
	if len(entry.Keys) == 0 {
		return fmt.Errorf("%s is recorded by key and cannot be recorded whole", path)
	}
	held := t.snap.Files[at]
	var missing []string
	for _, key := range entry.Keys {
		if _, found := held.Keys[key]; !found {
			missing = append(missing, key)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	current, err := fsx.Inspect(path)
	if err != nil {
		return err
	}
	scratch := taker{store: t.store, blobs: t.blobs, root: held.Root}
	if err := scratch.recordKeys(entry.Tool, path, current, missing, entry.RedactKeys); err != nil {
		return err
	}
	added := scratch.snap.Files[0]
	maps.Copy(held.Keys, added.Keys)
	held.Redacted = union(held.Redacted, added.Redacted)
	t.snap.Files[at] = held
	t.snap.Entries = append(t.snap.Entries, plan.SnapshotEntry{Tool: entry.Tool, Path: path, Root: entry.Root, Keys: missing, RedactKeys: entry.RedactKeys})
	return nil
}

func union(a, b []string) []string {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

func (s Store) rewrite(snap *Snapshot, blobs map[string][]byte) error {
	for _, sum := range sortedKeys(blobs) {
		if err := s.writeBlob(sum, blobs[sum]); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("encode snapshot %s: %w", snap.ID, err)
	}
	path := filepath.Join(s.Env.BackupDir(), snap.ID, snapshotFile)
	return fsx.WriteAtomic(s.Env.BackupDir(), path, append(data, '\n'), 0o600)
}
