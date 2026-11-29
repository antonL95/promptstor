package geminicli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tailscale/hujson"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

const unconfirmedRouteReason = `add "promptstor.md" to context.fileName in ~/.gemini/settings.json`

type noSnapshot struct{}

func (noSnapshot) Snapshot(string, []plan.SnapshotEntry) (string, error) { return "snap", nil }

func sharedRule() library.Item {
	return library.Item{ID: "ps_always", Kind: library.KindRule, Name: "Reviews", Order: 10, Body: "## Reviews\n\nBe critical.\n"}
}

func geminiPath(tg adapter.Target, name string) string {
	return filepath.Join(tg.Env.Home, ".gemini", name)
}

func setContextFileName(t *testing.T, tg adapter.Target, value string) {
	t.Helper()
	path := geminiPath(tg, "settings.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(string(data), "{\n", "{\n  \"context\": { \"fileName\": "+value+" },\n", 1)
	write(t, path, doc)
}

func contextFileNames(t *testing.T, tg adapter.Target) []string {
	t.Helper()
	data, err := os.ReadFile(geminiPath(tg, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	standard, err := hujson.Standardize(data)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Context struct {
			FileName []string `json:"fileName"`
		} `json:"context"`
	}
	if err := json.Unmarshal(standard, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Context.FileName
}

func applyUnits(t *testing.T, tg adapter.Target, units []plan.Unit) {
	t.Helper()
	var m manifest.Manifest
	changes := diff(t, units)
	for _, c := range changes {
		if c.Blocked != "" {
			t.Fatalf("%s blocked: %s", relative(tg, c.Path), c.Blocked)
		}
	}
	held, err := fsx.Hold(tg.Env.LockPath(), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	if _, err := plan.Apply(held, changes, noSnapshot{}, &m, tg.Env.ManifestPath()); err != nil {
		t.Fatal(err)
	}
}

func unitKeys(tg adapter.Target, units []plan.Unit) []string {
	var keys []string
	for _, u := range units {
		keys = append(keys, string(u.Kind)+" "+relative(tg, u.Path)+" "+u.Key)
	}
	return keys
}

func TestSymlinkedRulesFileUsesSideFile(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.GeminiCLI)
	link := geminiPath(tg, "GEMINI.md")
	before, err := os.ReadFile(link)
	if err != nil {
		t.Fatal(err)
	}
	units, unsupported := export(t, tg, []library.Item{sharedRule()})
	if len(unsupported) != 0 {
		t.Fatalf("unsupported %+v", unsupported)
	}
	want := []string{
		"file <home>/.gemini/promptstor.md ",
		"json-element <home>/.gemini/settings.json /context/fileName@=GEMINI.md",
		"json-element <home>/.gemini/settings.json /context/fileName@=promptstor.md",
	}
	if got := unitKeys(tg, units); !slices.Equal(got, want) {
		t.Fatalf("units %q", got)
	}
	for _, u := range units {
		if !reflect.DeepEqual(u.Items, []library.ID{"ps_always"}) || u.StandsIn != link {
			t.Errorf("unit %s items %v", u.Key, u.Items)
		}
	}
	applyUnits(t, tg, units)
	written, err := os.ReadFile(geminiPath(tg, "promptstor.md"))
	if err != nil || !strings.Contains(string(written), "## Reviews\n\nBe critical.\n") {
		t.Errorf("side file %q %v", written, err)
	}
	if names := contextFileNames(t, tg); !slices.Equal(names, []string{"GEMINI.md", "promptstor.md"}) {
		t.Errorf("context.fileName %q", names)
	}
	settings, err := os.ReadFile(geminiPath(tg, "settings.json"))
	if err != nil || !strings.Contains(string(settings), "// written by hand") {
		t.Errorf("settings lost its comments: %s", settings)
	}
	entry, err := fsx.Inspect(link)
	if err != nil || !entry.IsLink {
		t.Fatalf("memory file is no longer a symlink: %+v %v", entry, err)
	}
	if after, err := os.ReadFile(link); err != nil || string(after) != string(before) {
		t.Errorf("symlinked memory file changed: %q", after)
	}
	again, _ := export(t, tg, []library.Item{sharedRule()})
	if got := unitKeys(tg, again); !slices.Equal(got, want) {
		t.Errorf("second export units %q", got)
	}
	for _, c := range diff(t, again) {
		if c.Op != plan.OpNoop && c.Path == geminiPath(tg, "settings.json") {
			t.Errorf("second export changes settings: %s", c.After)
		}
	}
}

func TestSideFileAppendsToExistingContextFileNames(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.GeminiCLI)
	setContextFileName(t, tg, `["GEMINI.md", "NOTES.md"]`)
	units, unsupported := export(t, tg, []library.Item{sharedRule()})
	if len(unsupported) != 0 {
		t.Fatalf("unsupported %+v", unsupported)
	}
	applyUnits(t, tg, units)
	if names := contextFileNames(t, tg); !slices.Equal(names, []string{"GEMINI.md", "NOTES.md", "promptstor.md"}) {
		t.Errorf("context.fileName %q", names)
	}
}

func TestRegularRulesFileKeepsManagedSection(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.GeminiCLI)
	memory := geminiPath(tg, "GEMINI.md")
	if err := os.Remove(memory); err != nil {
		t.Fatal(err)
	}
	write(t, memory, "# Mine\n")
	units, unsupported := export(t, tg, []library.Item{sharedRule()})
	want := []string{"md-section <home>/.gemini/GEMINI.md "}
	if got := unitKeys(tg, units); len(unsupported) != 0 || !slices.Equal(got, want) {
		t.Errorf("units %q unsupported %+v", got, unsupported)
	}
}

func TestExternalRulesFileUsesSideFile(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.GeminiCLI)
	memory := geminiPath(tg, "GEMINI.md")
	if err := os.Remove(memory); err != nil {
		t.Fatal(err)
	}
	write(t, memory, "# Mine\n")
	tg.External = []string{memory}
	units, _ := export(t, tg, []library.Item{sharedRule()})
	if len(units) != 3 || units[0].Path != geminiPath(tg, "promptstor.md") {
		t.Errorf("units %q", unitKeys(tg, units))
	}
}

func TestSideFileRouteUnconfirmedIsReported(t *testing.T) {
	cases := map[string]func(t *testing.T, tg adapter.Target) adapter.Target{
		"string file name": func(t *testing.T, tg adapter.Target) adapter.Target {
			setContextFileName(t, tg, `"GEMINI.md"`)
			return tg
		},
		"symlinked settings": func(t *testing.T, tg adapter.Target) adapter.Target {
			settings := geminiPath(tg, "settings.json")
			if err := os.Rename(settings, filepath.Join(tg.Env.Home, "dotfiles", "gemini", "settings.json")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("../dotfiles/gemini/settings.json", settings); err != nil {
				t.Fatal(err)
			}
			return tg
		},
		"external settings": func(t *testing.T, tg adapter.Target) adapter.Target {
			tg.External = []string{geminiPath(tg, "settings.json")}
			return tg
		},
	}
	for name, prepare := range cases {
		t.Run(name, func(t *testing.T) {
			tg := prepare(t, target(t, "basic", adapter.ScopeUser, adapter.GeminiCLI))
			units, unsupported := export(t, tg, []library.Item{sharedRule()})
			want := []adapter.Unsupported{{ItemID: "ps_always", Name: "Reviews", Tool: adapter.GeminiCLI, Reason: unconfirmedRouteReason}}
			if len(units) != 0 || !reflect.DeepEqual(unsupported, want) {
				t.Errorf("units %q unsupported %+v", unitKeys(tg, units), unsupported)
			}
		})
	}
}

func TestSymlinkedGeminiFolderIsReported(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.GeminiCLI)
	folder := filepath.Join(tg.Env.Home, ".gemini")
	moved := filepath.Join(tg.Env.Home, "dotfiles", "gemini-folder")
	if err := os.Rename(folder, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("dotfiles/gemini-folder", folder); err != nil {
		t.Fatal(err)
	}
	units, unsupported := export(t, tg, []library.Item{sharedRule()})
	want := []adapter.Unsupported{{ItemID: "ps_always", Name: "Reviews", Tool: adapter.GeminiCLI, Reason: "~/.gemini is symlinked, and PromptStor never writes through a symlink"}}
	if len(units) != 0 || !reflect.DeepEqual(unsupported, want) {
		t.Errorf("units %q unsupported %+v", unitKeys(tg, units), unsupported)
	}
}
