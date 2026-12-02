package opencode_test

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
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

const (
	sideEntry              = "~/.config/opencode/promptstor.md"
	unconfirmedRouteReason = `add "~/.config/opencode/promptstor.md" to instructions in ~/.config/opencode/opencode.jsonc`
)

type noSnapshot struct{}

func (noSnapshot) Snapshot(string, []plan.SnapshotEntry) (string, error) { return "snap", nil }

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

func instructions(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	standard, err := hujson.Standardize(data)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Instructions []string `json:"instructions"`
	}
	if err := json.Unmarshal(standard, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Instructions
}

func TestSymlinkedRulesFileUsesSideFile(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.OpenCode)
	link := configDir(tg, "AGENTS.md")
	shared := configDir(tg, "opencode.json")
	beforeRules, err := os.ReadFile(link)
	if err != nil {
		t.Fatal(err)
	}
	beforeShared, err := os.ReadFile(shared)
	if err != nil {
		t.Fatal(err)
	}
	units, unsupported := export(t, tg, rule("ps_reviews", "Reviews"))
	if len(unsupported) != 0 {
		t.Fatalf("unsupported %+v", unsupported)
	}
	want := []string{
		"json-element <home>/.config/opencode/opencode.jsonc /instructions@=" + sideEntry,
		"file <home>/.config/opencode/promptstor.md ",
	}
	if got := unitKeys(tg, units); !slices.Equal(got, want) {
		t.Fatalf("units %q", got)
	}
	for _, u := range units {
		if u.StandsIn != link {
			t.Errorf("unit %s stands in for %q", u.Key, u.StandsIn)
		}
	}
	applyUnits(t, tg, units)
	written, err := os.ReadFile(configDir(tg, "promptstor.md"))
	if err != nil || !strings.Contains(string(written), "## Reviews\n\nText.\n") {
		t.Errorf("side file %q %v", written, err)
	}
	if got := instructions(t, configDir(tg, "opencode.jsonc")); !slices.Equal(got, []string{sideEntry}) {
		t.Errorf("instructions %q", got)
	}
	local, err := os.ReadFile(configDir(tg, "opencode.jsonc"))
	if err != nil || !strings.Contains(string(local), "// local additions go here") {
		t.Errorf("opencode.jsonc lost its comment: %s", local)
	}
	for path, before := range map[string][]byte{link: beforeRules, shared: beforeShared} {
		entry, err := fsx.Inspect(path)
		if err != nil || !entry.IsLink {
			t.Fatalf("%s is no longer a symlink: %+v %v", relative(tg, path), entry, err)
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
			t.Errorf("%s changed: %q", relative(tg, path), after)
		}
	}
}

func TestRegularRulesFileKeepsManagedSection(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.OpenCode)
	path := configDir(tg, "AGENTS.md")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	write(t, path, "# Mine\n")
	units, unsupported := export(t, tg, rule("ps_reviews", "Reviews"))
	want := []string{"md-section <home>/.config/opencode/AGENTS.md "}
	if got := unitKeys(tg, units); len(unsupported) != 0 || !slices.Equal(got, want) {
		t.Errorf("units %q unsupported %+v", got, unsupported)
	}
}

func TestExternalRulesFileUsesSideFile(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.OpenCode)
	path := configDir(tg, "AGENTS.md")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	write(t, path, "# Mine\n")
	tg.External = []string{path}
	units, _ := export(t, tg, rule("ps_reviews", "Reviews"))
	if len(units) != 2 || units[1].Path != configDir(tg, "promptstor.md") {
		t.Errorf("units %q", unitKeys(tg, units))
	}
}

func TestSideFileListedInAnotherConfigNeedsNoEntry(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.OpenCode)
	shared := filepath.Join(tg.Env.Home, "dotfiles", "opencode.json")
	data, err := os.ReadFile(shared)
	if err != nil {
		t.Fatal(err)
	}
	write(t, shared, strings.Replace(string(data), `"instructions": ["CONTRIBUTING.md"]`, `"instructions": ["CONTRIBUTING.md", "`+sideEntry+`"]`, 1))
	units, unsupported := export(t, tg, rule("ps_reviews", "Reviews"))
	want := []string{"file <home>/.config/opencode/promptstor.md "}
	if got := unitKeys(tg, units); len(unsupported) != 0 || !slices.Equal(got, want) {
		t.Errorf("units %q unsupported %+v", got, unsupported)
	}
}

func TestSideFileEntryWrittenToLocalConfigStaysDesired(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.OpenCode)
	first, _ := export(t, tg, rule("ps_reviews", "Reviews"))
	applyUnits(t, tg, first)
	second, unsupported := export(t, tg, rule("ps_reviews", "Reviews"))
	if got, want := unitKeys(tg, second), unitKeys(tg, first); len(unsupported) != 0 || !slices.Equal(got, want) {
		t.Errorf("second export units %q, want %q, unsupported %+v", got, want, unsupported)
	}
}

func TestSideFileListedByUserInSymlinkedLocalConfigNeedsNoEntry(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.OpenCode)
	local := configDir(tg, "opencode.jsonc")
	moved := filepath.Join(tg.Env.Home, "dotfiles", "opencode.jsonc")
	write(t, moved, "{\n  \"instructions\": [\""+sideEntry+"\"]\n}\n")
	if err := os.Remove(local); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../dotfiles/opencode.jsonc", local); err != nil {
		t.Fatal(err)
	}
	units, unsupported := export(t, tg, rule("ps_reviews", "Reviews"))
	want := []string{"file <home>/.config/opencode/promptstor.md "}
	if got := unitKeys(tg, units); len(unsupported) != 0 || !slices.Equal(got, want) {
		t.Errorf("units %q unsupported %+v", got, unsupported)
	}
}

func TestSideFileOutsideHomeUsesAbsolutePath(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.OpenCode)
	outside := t.TempDir()
	tg.Env.Getenv = func(name string) string {
		if name == "OPENCODE_CONFIG_DIR" {
			return outside
		}
		return ""
	}
	if err := os.Symlink(filepath.Join(tg.Env.Home, "dotfiles", "AGENTS.md"), filepath.Join(outside, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	units, unsupported := export(t, tg, rule("ps_reviews", "Reviews"))
	side := filepath.Join(outside, "promptstor.md")
	want := []string{"json-element " + filepath.Join(outside, "opencode.jsonc") + " /instructions@=" + side, "file " + side + " "}
	if got := unitKeys(tg, units); len(unsupported) != 0 || !slices.Equal(got, want) {
		t.Errorf("units %q unsupported %+v", got, unsupported)
	}
}

func TestSideFileRouteUnconfirmedIsReported(t *testing.T) {
	cases := map[string]func(t *testing.T, tg adapter.Target) adapter.Target{
		"symlinked opencode.jsonc": func(t *testing.T, tg adapter.Target) adapter.Target {
			local := configDir(tg, "opencode.jsonc")
			if err := os.Rename(local, filepath.Join(tg.Env.Home, "dotfiles", "opencode.jsonc")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("../../dotfiles/opencode.jsonc", local); err != nil {
				t.Fatal(err)
			}
			return tg
		},
		"external opencode.jsonc": func(t *testing.T, tg adapter.Target) adapter.Target {
			tg.External = []string{configDir(tg, "opencode.jsonc")}
			return tg
		},
		"instructions not a list": func(t *testing.T, tg adapter.Target) adapter.Target {
			write(t, configDir(tg, "opencode.jsonc"), "{\n  \"instructions\": \"NOTES.md\"\n}\n")
			return tg
		},
	}
	for name, prepare := range cases {
		t.Run(name, func(t *testing.T) {
			tg := prepare(t, target(t, "basic", adapter.ScopeUser, adapter.OpenCode))
			units, unsupported := export(t, tg, rule("ps_reviews", "Reviews"))
			want := []adapter.Unsupported{unsupportedFor("ps_reviews", "Reviews", unconfirmedRouteReason, false)}
			if len(units) != 0 || !reflect.DeepEqual(unsupported, want) {
				t.Errorf("units %q unsupported %+v", unitKeys(tg, units), unsupported)
			}
		})
	}
}
