package preview

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

func TestPlanWarnsAboutDeletingFileEditedByHand(t *testing.T) {
	changes := []plan.FileChange{
		{Path: "/x/edited.md", Op: plan.OpDelete, Before: []byte("edited\n"), EditedByHand: true},
		{Path: "/x/clean.md", Op: plan.OpDelete, Before: []byte("clean\n")},
	}
	var out bytes.Buffer

	if _, err := Plan(&out, engine.Plan{Changes: changes}, Options{}); err != nil {
		t.Fatal(err)
	}

	want := "deleting a file edited by hand: /x/edited.md\n" +
		"2 files to change, 0 blocked, 0 unsupported\n"
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
}

type linkedHome struct {
	home, unmanaged string
	changes         []plan.FileChange
}

func symlinkedHome(t *testing.T) linkedHome {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "dotfiles", "claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("dotfiles", "claude"), filepath.Join(home, ".claude")); err != nil {
		t.Fatal(err)
	}
	unmanaged := filepath.Join(home, "notes", "rules.md")
	if err := os.MkdirAll(filepath.Dir(unmanaged), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unmanaged, []byte("hand written\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	unit := func(path string) plan.Unit {
		return plan.Unit{Tool: "claude-code", Path: path, Root: home, Kind: manifest.UnitFile, Content: []byte("x\n"), Mode: 0o644}
	}
	desired := []plan.Unit{
		unit(filepath.Join(home, ".claude", "agents", "a.md")),
		unit(filepath.Join(home, ".claude", "skills", "b", "SKILL.md")),
		unit(filepath.Join(home, ".claude", "commands", "c.md")),
		unit(filepath.Join(home, "external", "d.md")),
		unit(unmanaged),
	}
	changes, err := plan.Diff(desired, manifest.Manifest{}, []string{"claude-code"}, plan.Options{External: []string{filepath.Join(home, "external")}})
	if err != nil {
		t.Fatal(err)
	}
	return linkedHome{home: home, unmanaged: unmanaged, changes: changes}
}

func TestSymlinkedAndExternalFilesAreSummarisedAndDoNotFail(t *testing.T) {
	h := symlinkedHome(t)
	var out bytes.Buffer

	failing, err := Plan(&out, engine.Plan{Changes: h.changes}, Options{})
	if err != nil {
		t.Fatal(err)
	}

	want := "blocked:\n" +
		"  " + h.unmanaged + ": not created by promptstor\n" +
		"skipped 3 symlinked files (see --verbose)\n" +
		"skipped 1 file managed externally (see --verbose)\n" +
		"0 files to change, 1 blocked, 0 unsupported\n"
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
	if failing != 1 {
		t.Errorf("failing count %d, want only the unmanaged file", failing)
	}
}

func TestSkippedFileCarryingADenyStillFails(t *testing.T) {
	changes := []plan.FileChange{
		{Path: "/x/.claude/settings.json", Blocked: "symlinked -> dotfiles/settings.json", Units: []plan.Unit{{Kind: manifest.UnitJSONElement, Key: "/permissions/deny@=Bash(rm -rf *)", Items: []library.ID{"ps_deny"}}}},
		{Path: "/x/.claude/skills/a/SKILL.md", Blocked: "symlinked -> dotfiles/skills/a/SKILL.md", Units: []plan.Unit{{Kind: manifest.UnitFile, Items: []library.ID{"ps_skill"}}}},
	}
	var out bytes.Buffer

	failing, err := Plan(&out, engine.Plan{Changes: changes, Protective: map[library.ID]bool{"ps_deny": true}}, Options{})
	if err != nil {
		t.Fatal(err)
	}

	want := "blocked:\n" +
		"  /x/.claude/settings.json: symlinked -> dotfiles/settings.json (holds a deny or an edit guard that would not be enforced)\n" +
		"skipped 1 symlinked file (see --verbose)\n" +
		"0 files to change, 1 blocked, 0 unsupported\n"
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
	if failing != 1 {
		t.Errorf("failing count %d, want 1", failing)
	}
}

func TestVerboseListsEverySkippedFile(t *testing.T) {
	h := symlinkedHome(t)
	var out bytes.Buffer

	failing, err := Plan(&out, engine.Plan{Changes: h.changes}, Options{Verbose: true})
	if err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(h.home, ".claude")
	symlinked := "symlinked -> " + filepath.Join("dotfiles", "claude") + " (parent directory " + link + ")"
	want := "blocked:\n" +
		"  " + h.unmanaged + ": not created by promptstor\n" +
		"skipped:\n" +
		"  " + filepath.Join(link, "agents", "a.md") + ": " + symlinked + "\n" +
		"  " + filepath.Join(link, "commands", "c.md") + ": " + symlinked + "\n" +
		"  " + filepath.Join(link, "skills", "b", "SKILL.md") + ": " + symlinked + "\n" +
		"  " + filepath.Join(h.home, "external", "d.md") + ": managed externally: " + filepath.Join(h.home, "external") + "\n" +
		"0 files to change, 1 blocked, 0 unsupported\n"
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
	if failing != 1 {
		t.Errorf("failing count %d", failing)
	}
}
