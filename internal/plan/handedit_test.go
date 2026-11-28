package plan_test

import (
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

func handEditedSettings(t *testing.T) (string, manifest.Manifest, []plan.Unit, string) {
	t.Helper()
	env := home(t)
	path := at(env, "settings.json")
	before := `{"a": {"v": 5}, "b": {"v": 1}}` + "\n"
	write(t, path, before)
	var m manifest.Manifest
	for _, key := range []string{"/a", "/b"} {
		hash, err := manifest.Hash(manifest.UnitJSON, []byte(`{"v":1}`))
		if err != nil {
			t.Fatal(err)
		}
		m.Put(manifest.Entry{Tool: adapter.Codex, Path: path, Root: env.Home, Unit: manifest.UnitJSON, Key: key, Hash: hash})
	}
	unit := func(key, content string) plan.Unit {
		return plan.Unit{Tool: adapter.Codex, Path: path, Root: env.Home, Kind: manifest.UnitJSON, Key: key, Content: []byte(content), Mode: 0o644}
	}
	return path, m, []plan.Unit{unit("/a", `{"v":2}`), unit("/b", `{"v":3}`)}, before
}

func TestHandEditInsideAnOwnedUnitBlocksTheFile(t *testing.T) {
	path, m, units, _ := handEditedSettings(t)

	changes := diff(t, units, m, []string{adapter.Codex}, plan.Options{})

	c := only(t, changes, path)
	if c.Blocked != plan.ReasonEditedByHand+" (/a)" || c.Op != plan.OpNoop || c.After != nil {
		t.Errorf("op %s blocked %q after %q", c.Op, c.Blocked, c.After)
	}
}

func TestOverwriteLetsTheLibraryReplaceAHandEdit(t *testing.T) {
	path, m, units, _ := handEditedSettings(t)

	changes := diff(t, units, m, []string{adapter.Codex}, plan.Options{Overwrite: []plan.UnitRef{{Path: path, Key: "/a"}}})

	c := only(t, changes, path)
	if c.Blocked != "" || c.Op != plan.OpUpdate {
		t.Fatalf("op %s blocked %q", c.Op, c.Blocked)
	}
}

func TestHandEditThatMatchesTheLibraryIsNotReportedAsOverwritten(t *testing.T) {
	env := home(t)
	path := at(env, "settings.json")
	write(t, path, `{"a": {"v": 2}, "b": {"v": 1}}`+"\n")
	var m manifest.Manifest
	for key, old := range map[string]string{"/a": `{"v":1}`, "/b": `{"v":1}`} {
		hash, err := manifest.Hash(manifest.UnitJSON, []byte(old))
		if err != nil {
			t.Fatal(err)
		}
		m.Put(manifest.Entry{Tool: adapter.Codex, Path: path, Root: env.Home, Unit: manifest.UnitJSON, Key: key, Hash: hash})
	}
	unit := func(key, content string) plan.Unit {
		return plan.Unit{Tool: adapter.Codex, Path: path, Root: env.Home, Kind: manifest.UnitJSON, Key: key, Content: []byte(content), Mode: 0o644}
	}

	changes := diff(t, []plan.Unit{unit("/a", `{"v":2}`), unit("/b", `{"v":3}`)}, m, []string{adapter.Codex}, plan.Options{})

	c := only(t, changes, path)
	if c.Op != plan.OpUpdate || c.Blocked != "" {
		t.Errorf("op %s blocked %q, want an update: /a already holds the library content and /b was not edited", c.Op, c.Blocked)
	}
}

func TestDiffMarksDeletionOfFileEditedByHand(t *testing.T) {
	for name, current := range map[string]string{"edited": "a, edited by hand\n", "unchanged": "a\n"} {
		t.Run(name, func(t *testing.T) {
			env := home(t)
			path := at(env, "notes/a.md")
			write(t, path, current)
			hash, err := manifest.Hash(manifest.UnitFile, []byte("a\n"))
			if err != nil {
				t.Fatal(err)
			}
			var m manifest.Manifest
			m.Put(manifest.Entry{Tool: adapter.Codex, Path: path, Root: env.Home, Unit: manifest.UnitFile, Hash: hash})

			changes := diff(t, nil, m, []string{adapter.Codex}, plan.Options{})

			c := only(t, changes, path)
			if c.Op != plan.OpDelete {
				t.Fatalf("op %s blocked %q", c.Op, c.Blocked)
			}
			if want := name == "edited"; c.EditedByHand != want {
				t.Errorf("edited by hand %v, want %v", c.EditedByHand, want)
			}
		})
	}
}
