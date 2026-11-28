package ci

import (
	"bytes"
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

func (r *report) compareBlocked(name string, c plan.FileChange) error {
	if strings.HasPrefix(c.Blocked, plan.ReasonExternal) {
		r.printf("note: %s: %s\n", name, c.Blocked)
		return nil
	}
	target, inside := r.linkTarget(c)
	if !c.Informational() || !inside {
		r.problem("blocked: %s: %s\n", name, c.Blocked)
		return nil
	}
	data, exists, err := readTarget(target)
	if err != nil {
		r.problem("blocked: %s: %s (the target cannot be read: %v)\n", name, c.Blocked, err)
		return nil
	}
	r.printf("note: %s: %s\n", name, c.Blocked)
	c.Before, c.Exists = data, exists
	return r.compareUnits(name, c, target)
}

func (r *report) linkTarget(c plan.FileChange) (string, bool) {
	link := cmp.Or(c.Link, c.Path)
	resolvedLink, err := filepath.EvalSymlinks(link)
	if err != nil {
		return "", false
	}
	rest, err := filepath.Rel(link, c.Path)
	if err != nil || !filepath.IsLocal(rest) && rest != "." {
		return "", false
	}
	root, err := filepath.EvalSymlinks(r.root)
	if err != nil {
		return "", false
	}
	target, err := resolveExisting(filepath.Join(resolvedLink, rest))
	if err != nil {
		return "", false
	}
	_, inside := fsx.Within([]string{root}, target)
	return target, inside
}

func resolveExisting(path string) (string, error) {
	var missing []string
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			return filepath.Join(append([]string{resolved}, missing...)...), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", err
		}
		missing = append([]string{filepath.Base(path)}, missing...)
		path = parent
	}
}

func readTarget(path string) ([]byte, bool, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	case err != nil:
		return nil, false, err
	case !info.Mode().IsRegular():
		return nil, false, errors.New("not a regular file")
	}
	data, err := os.ReadFile(path)
	return data, err == nil, err
}

func importsOnly(u plan.Unit, linkPath, target string) bool {
	if u.Kind != manifest.UnitSection {
		return false
	}
	var lines []string
	for line := range bytes.Lines(u.Content) {
		text := strings.TrimSpace(string(line))
		if text != "" && !strings.HasPrefix(text, "<!--") {
			lines = append(lines, text)
		}
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "@") {
		return false
	}
	imported, err := filepath.EvalSymlinks(filepath.Join(filepath.Dir(linkPath), strings.TrimPrefix(lines[0], "@")))
	return err == nil && imported == target
}
