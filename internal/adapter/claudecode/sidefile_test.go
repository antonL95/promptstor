package claudecode_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

type noSnapshot struct{}

func (noSnapshot) Snapshot(string, []plan.SnapshotEntry) (string, error) { return "snap", nil }

func sharedRule() library.Item {
	return library.Item{ID: "ps_always", Kind: library.KindRule, Name: "Reviews", Order: 10, Body: "## Reviews\n\nBe critical.\n"}
}

func linkRulesFile(t *testing.T, tg adapter.Target) string {
	t.Helper()
	path := filepath.Join(tg.Env.Home, ".claude", "CLAUDE.md")
	moved := filepath.Join(tg.Env.Home, "dotfiles", "CLAUDE.md")
	if err := os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../dotfiles/CLAUDE.md", path); err != nil {
		t.Fatal(err)
	}
	return path
}

func applyUnits(t *testing.T, tg adapter.Target, units []plan.Unit) {
	t.Helper()
	var m manifest.Manifest
	changes, err := plan.Diff(units, m, []string{adapter.ClaudeCode}, plan.Options{})
	if err != nil {
		t.Fatal(err)
	}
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

func sideFile(tg adapter.Target) string {
	return filepath.Join(tg.Env.Home, ".claude", "rules", "promptstor.md")
}

func TestSymlinkedRulesFileUsesSideFile(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.ClaudeCode)
	link := linkRulesFile(t, tg)
	before, err := os.ReadFile(link)
	if err != nil {
		t.Fatal(err)
	}
	units, unsupported := export(t, tg, []library.Item{sharedRule()})
	if len(unsupported) != 0 || len(units) != 1 {
		t.Fatalf("units %s unsupported %+v", describe(tg, units), unsupported)
	}
	u := units[0]
	if u.Path != sideFile(tg) || u.Kind != manifest.UnitFile || u.StandsIn != link || !reflect.DeepEqual(u.Items, []library.ID{"ps_always"}) {
		t.Fatalf("unit %s", describe(tg, units))
	}
	applyUnits(t, tg, units)
	written, err := os.ReadFile(sideFile(tg))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), "## Reviews\n\nBe critical.\n") {
		t.Errorf("side file %q", written)
	}
	entry, err := fsx.Inspect(link)
	if err != nil || !entry.IsLink {
		t.Fatalf("rules file is no longer a symlink: %+v %v", entry, err)
	}
	after, err := os.ReadFile(link)
	if err != nil || string(after) != string(before) {
		t.Errorf("symlinked rules file changed: %q", after)
	}
}

func TestExternalRulesFileUsesSideFile(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.ClaudeCode)
	tg.External = []string{filepath.Join(tg.Env.Home, ".claude", "CLAUDE.md")}
	units, unsupported := export(t, tg, []library.Item{sharedRule()})
	if len(unsupported) != 0 || len(units) != 1 || units[0].Path != sideFile(tg) || units[0].Kind != manifest.UnitFile {
		t.Fatalf("units %s unsupported %+v", describe(tg, units), unsupported)
	}
}

func TestRegularRulesFileKeepsManagedSection(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.ClaudeCode)
	units, unsupported := export(t, tg, []library.Item{sharedRule()})
	if len(unsupported) != 0 || len(units) != 1 {
		t.Fatalf("units %s unsupported %+v", describe(tg, units), unsupported)
	}
	if units[0].Path != filepath.Join(tg.Env.Home, ".claude", "CLAUDE.md") || units[0].Kind != manifest.UnitSection {
		t.Errorf("unit %s", describe(tg, units))
	}
}

func TestReplacedSymlinkKeepsManagedSection(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.ClaudeCode)
	tg.ReplaceSymlinks = []string{linkRulesFile(t, tg)}
	units, _ := export(t, tg, []library.Item{sharedRule()})
	if len(units) != 1 || units[0].Kind != manifest.UnitSection {
		t.Errorf("units %s", describe(tg, units))
	}
}

func TestSymlinkedRulesFolderIsReported(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.ClaudeCode)
	linkRulesFile(t, tg)
	rules := filepath.Join(tg.Env.Home, ".claude", "rules")
	if err := os.Rename(rules, filepath.Join(tg.Env.Home, "dotfiles", "rules")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../dotfiles/rules", rules); err != nil {
		t.Fatal(err)
	}
	units, unsupported := export(t, tg, []library.Item{sharedRule()})
	want := []adapter.Unsupported{{ItemID: "ps_always", Name: "Reviews", Tool: adapter.ClaudeCode, Reason: "~/.claude/rules is symlinked, and PromptStor never writes through a symlink"}}
	if len(units) != 0 || !reflect.DeepEqual(unsupported, want) {
		t.Errorf("units %s unsupported %+v", describe(tg, units), unsupported)
	}
}

func TestSideFileNameTakenByScopedRuleIsReported(t *testing.T) {
	tg := target(t, "basic", adapter.ScopeUser, adapter.ClaudeCode)
	linkRulesFile(t, tg)
	scoped := library.Item{ID: "ps_scoped", Kind: library.KindRule, Name: "PromptStor", Activation: library.ActivationFiles, Scope: []string{"**/*.go"}, Body: "## PromptStor\n\nScoped.\n"}
	units, unsupported := export(t, tg, []library.Item{sharedRule(), scoped})
	if len(units) != 1 || units[0].Items[0] != "ps_always" {
		t.Errorf("units %s", describe(tg, units))
	}
	if len(unsupported) != 1 || unsupported[0].ItemID != "ps_scoped" {
		t.Errorf("unsupported %+v", unsupported)
	}
}
