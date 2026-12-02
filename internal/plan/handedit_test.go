package plan_test

import (
	"strings"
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

func TestDeletingAFileEditedByHand(t *testing.T) {
	for name, c := range map[string]struct {
		current   string
		opt       func(path string) plan.Options
		op        plan.Op
		blocked   string
		editedFor bool
	}{
		"unchanged": {current: "a\n", op: plan.OpDelete},
		"edited":    {current: "a, edited by hand\n", op: plan.OpNoop, blocked: plan.ReasonEditedByHand + " (file)"},
		"overwrite": {current: "a, edited by hand\n", op: plan.OpDelete, editedFor: true, opt: func(path string) plan.Options {
			return plan.Options{Overwrite: []plan.UnitRef{{Path: path}}}
		}},
		"release": {current: "a, edited by hand\n", op: plan.OpNoop, opt: func(path string) plan.Options {
			return plan.Options{Release: []plan.UnitRef{{Path: path}}}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			env := home(t)
			path := at(env, "notes/a.md")
			write(t, path, c.current)
			hash, err := manifest.Hash(manifest.UnitFile, []byte("a\n"))
			if err != nil {
				t.Fatal(err)
			}
			var m manifest.Manifest
			m.Put(manifest.Entry{Tool: adapter.Codex, Path: path, Root: env.Home, Unit: manifest.UnitFile, Hash: hash})
			opt := plan.Options{}
			if c.opt != nil {
				opt = c.opt(path)
			}

			changes := diff(t, nil, m, []string{adapter.Codex}, opt)

			got := only(t, changes, path)
			if got.Op != c.op || got.Blocked != c.blocked || got.EditedByHand != c.editedFor {
				t.Errorf("op %s blocked %q edited %v, want %s %q %v", got.Op, got.Blocked, got.EditedByHand, c.op, c.blocked, c.editedFor)
			}
			if name == "release" && len(got.Removed) != 1 {
				t.Errorf("release does not drop the entry: %+v", got.Removed)
			}
		})
	}
}

func TestRemovingAUnitEditedByHand(t *testing.T) {
	for name, c := range map[string]struct {
		opt     func(path string) plan.Options
		blocked string
		after   string
	}{
		"blocked": {blocked: plan.ReasonEditedByHand + " (/a)"},
		"overwrite": {after: "b", opt: func(path string) plan.Options {
			return plan.Options{Overwrite: []plan.UnitRef{{Path: path, Key: "/a"}}}
		}},
		"release": {after: "keep", opt: func(path string) plan.Options { return plan.Options{Release: []plan.UnitRef{{Path: path, Key: "/a"}}} }},
	} {
		t.Run(name, func(t *testing.T) {
			path, m, units, _ := handEditedSettings(t)
			opt := plan.Options{}
			if c.opt != nil {
				opt = c.opt(path)
			}

			changes := diff(t, units[1:], m, []string{adapter.Codex}, opt)

			got := only(t, changes, path)
			if got.Blocked != c.blocked {
				t.Fatalf("blocked %q, want %q", got.Blocked, c.blocked)
			}
			after := string(got.After)
			switch c.after {
			case "b":
				if strings.Contains(after, `"a"`) {
					t.Errorf("the edited unit was kept:\n%s", after)
				}
			case "keep":
				if !strings.Contains(after, `"a": {"v": 5}`) {
					t.Errorf("the released unit was not left as it was:\n%s", after)
				}
			}
		})
	}
}

func TestEveryEditedUnitIsNamed(t *testing.T) {
	path, m, units, _ := handEditedSettings(t)
	write(t, path, `{"a": {"v": 5}, "b": {"v": 7}}`+"\n")

	changes := diff(t, units, m, []string{adapter.Codex}, plan.Options{})

	if got := only(t, changes, path).Blocked; got != plan.ReasonEditedByHand+" (/a, /b)" {
		t.Errorf("blocked %q", got)
	}
}
