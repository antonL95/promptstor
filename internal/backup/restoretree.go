package backup

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/manifest"
)

const reasonUnknownFiles = "holds files PromptStor did not create: %s"

func (r *restorer) removeCreatedTree(dir string) error {
	var files, dirs []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case r.removed[path]:
			if entry.IsDir() {
				return filepath.SkipDir
			}
		case entry.IsDir():
			dirs = append(dirs, path)
		default:
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("read %s: %w", dir, err)
	}
	created, err := r.createdFiles()
	if err != nil {
		return err
	}
	var unknown []string
	for _, path := range files {
		if !created[path] || Excluded(r.store.Env, path) {
			relative, _ := filepath.Rel(dir, path)
			unknown = append(unknown, relative)
		}
	}
	if len(unknown) > 0 {
		r.act(dir, OpBlocked, fmt.Sprintf(reasonUnknownFiles, strings.Join(unknown, ", ")))
		return nil
	}
	for _, path := range files {
		r.act(path, OpDelete, "")
		if err := r.remove(path); err != nil {
			return err
		}
	}
	for _, path := range slices.Backward(dirs) {
		r.act(path, OpDelete, "")
		if err := r.remove(path); err != nil {
			return err
		}
	}
	return nil
}

func (r *restorer) createdFiles() (map[string]bool, error) {
	if r.created != nil {
		return r.created, nil
	}
	created := map[string]bool{}
	snaps, err := r.store.List()
	if err != nil {
		return nil, err
	}
	for _, snap := range snaps {
		if !snap.Created.After(r.plan.Snapshot.Created) {
			continue
		}
		for _, f := range snap.Files {
			if f.Kind == KindAbsent && f.Keys == nil {
				created[f.Path] = true
			}
		}
	}
	m, err := manifest.Load(r.store.Env.ManifestPath())
	if err != nil {
		return nil, err
	}
	for _, entry := range m.Entries {
		created[entry.Path] = true
	}
	r.created = created
	return created, nil
}
