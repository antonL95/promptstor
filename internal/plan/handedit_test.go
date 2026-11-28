package plan_test

import (
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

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
	if c.Op != plan.OpUpdate {
		t.Fatalf("op %s blocked %q", c.Op, c.Blocked)
	}
	if len(c.HandEdits) != 0 {
		t.Errorf("hand edits %+v, want none: /a already holds the library content and /b was not edited", c.HandEdits)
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
