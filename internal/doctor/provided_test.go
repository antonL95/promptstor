package doctor_test

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/backup"
	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/plan"
)

const dotfilesServers = `{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "tracker": { "type": "local", "command": ["example-tracker", "--verbose"], "environment": { "MODE": "readonly" } },
      "docs": { "type": "remote", "url": "https://docs.example.com/mcp" }
    }
  }
}
`

func linkedOpencode(t *testing.T) (paths.Env, string, string, string) {
	t.Helper()
	env := fixtureHome(t)
	dotfiles := filepath.Join(env.Home, "dotfiles", "opencode.json")
	config := filepath.Join(env.Home, ".config", "opencode")
	jsonc := filepath.Join(config, "opencode.jsonc")
	linked := filepath.Join(config, "opencode.json")
	for path, content := range map[string]string{dotfiles: dotfilesServers, jsonc: "{\n  \"$schema\": \"https://opencode.ai/config.json\"\n}\n"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(dotfiles, linked); err != nil {
		t.Fatal(err)
	}
	return env, dotfiles, linked, jsonc
}

func TestFirstRunWritesNoShadowCopyOfServersOpencodeAlreadyLoads(t *testing.T) {
	env, _, linked, jsonc := linkedOpencode(t)

	out, _ := run(t, env, &script{}, doctor.Options{DryRun: true, Details: true})
	firstRun(t, env)

	if got := read(t, jsonc); strings.Contains(got, "example-tracker") || strings.Contains(got, "docs.example.com") {
		t.Errorf("opencode.jsonc holds a shadow copy:\n%s", got)
	}
	for _, name := range []string{"tracker", "docs"} {
		if !strings.Contains(out, "opencode: "+name+" provided by "+linked) {
			t.Errorf("plan does not show %s as provided by opencode.json:\n%s", name, out)
		}
	}
	check, code := run(t, env, &script{}, doctor.Options{Check: true})
	if code != 0 {
		t.Errorf("doctor --check exit %d:\n%s", code, check)
	}
}

const (
	removeCopy   = "Remove PromptStor's copy"
	stopManaging = "Stop managing"
)

func listSnapshots(t *testing.T, env paths.Env) []backup.Snapshot {
	t.Helper()
	snaps, err := backup.Store{Env: env}.List()
	if err != nil {
		t.Fatal(err)
	}
	return snaps
}

func shareWith(t *testing.T, env paths.Env, kind library.Kind, name, tool string) {
	t.Helper()
	it, found := libraryItem(t, env, kind, name)
	if !found {
		t.Fatalf("setup: no %s %q in the library", kind, name)
	}
	it.Targets.Include = append(it.Targets.Include, tool)
	slices.Sort(it.Targets.Include)
	if _, err := library.WriteItem(env.LibraryDir(), it); err != nil {
		t.Fatal(err)
	}
	if _, _, err := newEngine(t, env).Sync("", plan.Options{}); err != nil {
		t.Fatal(err)
	}
}

func ownedShadowCopy(t *testing.T) (paths.Env, string, string) {
	t.Helper()
	env := fixtureHome(t)
	config := filepath.Join(env.Home, ".config", "opencode")
	jsonc := filepath.Join(config, "opencode.jsonc")
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jsonc, []byte("{\n  \"$schema\": \"https://opencode.ai/config.json\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeState := `{"mcpServers":{"tracker":{"type":"stdio","command":"example-tracker","args":["--verbose"],"env":{"MODE":"readonly"}}}}`
	if err := os.WriteFile(filepath.Join(env.Home, ".claude.json"), []byte(claudeState), 0o600); err != nil {
		t.Fatal(err)
	}
	firstRun(t, env)
	shareWith(t, env, library.KindMCP, "tracker", "opencode")
	if !strings.Contains(read(t, jsonc), "example-tracker") {
		t.Fatalf("setup: tracker not owned in opencode.jsonc:\n%s", read(t, jsonc))
	}
	dotfiles := filepath.Join(env.Home, "dotfiles", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(dotfiles), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dotfiles, []byte(strings.Replace(dotfilesServers, "--verbose", "--quiet", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(config, "opencode.json")
	if err := os.Symlink(dotfiles, linked); err != nil {
		t.Fatal(err)
	}
	return env, linked, jsonc
}

func TestConflictNamesTheOwnedCopyThatOverridesTheOtherFile(t *testing.T) {
	env, linked, jsonc := ownedShadowCopy(t)

	check, code := run(t, env, &script{}, doctor.Options{Check: true})

	if code != 1 || !strings.Contains(check, "conflict: defined in "+linked) || !strings.Contains(check, "PromptStor's copy in "+jsonc+" currently overrides it") {
		t.Errorf("doctor --check exit %d:\n%s", code, check)
	}
}

func TestOwnedCopyThatDiffersNamesTheFileItOverrides(t *testing.T) {
	env, linked, jsonc := ownedShadowCopy(t)
	items, err := filepath.Glob(filepath.Join(env.LibraryDir(), "mcp", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range items {
		if data := read(t, path); strings.Contains(data, "example-tracker") {
			write(t, path, strings.Replace(data, "--verbose", "--loud", 1))
		}
	}

	check, code := run(t, env, &script{}, doctor.Options{Check: true})

	if code != 1 || !strings.Contains(check, "conflict: defined in "+linked) || !strings.Contains(check, "PromptStor's copy in "+jsonc+" currently overrides it") || strings.Contains(check, "conflict: defined in "+jsonc) {
		t.Errorf("doctor --check exit %d:\n%s", code, check)
	}
}

func TestDoctorRemembersANoToStopManaging(t *testing.T) {
	env, linked, jsonc := adoptedCopyBesideDotfiles(t)
	question := stopManaging + " tracker?\n  in " + shown(env, jsonc)

	first := &script{answers: []answer{{stopManaging, "no"}, {syncNow, "yes"}}}
	run(t, env, first, doctor.Options{})
	if !first.wasAsked(question) {
		t.Fatalf("questions %v", first.asked)
	}
	info, err := os.Stat(env.KeptCopiesPath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}

	second := &script{}
	run(t, env, second, doctor.Options{})
	if second.wasAsked(question) {
		t.Errorf("asked again after a remembered no: %v", second.asked)
	}
	if !managesTracker(t, env, jsonc) {
		t.Error("the copy is no longer managed")
	}

	dotfiles, err := filepath.EvalSymlinks(linked)
	if err != nil {
		t.Fatal(err)
	}
	write(t, dotfiles, strings.Replace(dotfilesServers, "--verbose", "--debug", 1))
	third := &script{}
	run(t, env, third, doctor.Options{})
	if !third.wasAsked(question) {
		t.Errorf("not asked again after the overridden definition changed: %v", third.asked)
	}
}

func TestYesDoesNotRememberANoToStopManaging(t *testing.T) {
	env, _, jsonc := adoptedCopyBesideDotfiles(t)

	run(t, env, doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true), doctor.Options{Yes: true})

	if _, err := os.Stat(env.KeptCopiesPath()); !os.IsNotExist(err) {
		t.Errorf("--yes recorded a decision: %v", err)
	}
	later := &script{}
	run(t, env, later, doctor.Options{})
	if !later.wasAsked(stopManaging + " tracker?\n  in " + shown(env, jsonc)) {
		t.Errorf("not asked after a --yes run: %v", later.asked)
	}
}

func TestStaleOwnedCopyIsBlamedWhenTheOverriddenFileMatchesTheLibrary(t *testing.T) {
	env, linked, jsonc := ownedShadowCopy(t)
	dotfiles, err := filepath.EvalSymlinks(linked)
	if err != nil {
		t.Fatal(err)
	}
	write(t, dotfiles, dotfilesServers)
	write(t, jsonc, strings.Replace(read(t, jsonc), "--verbose", "--quiet", 1))

	check, code := run(t, env, &script{}, doctor.Options{Check: true})

	want := "conflict: defined in " + jsonc + " with different content, which opencode loads; it overrides " + linked + ", which matches the library"
	if code != 1 || !strings.Contains(check, want) || strings.Contains(check, "conflict: defined in "+linked+" with") || !strings.Contains(check, "PromptStor's copy in "+jsonc) {
		t.Errorf("doctor --check exit %d, want %q:\n%s", code, want, check)
	}
}

func TestDoctorRemovesTheOwnedShadowCopy(t *testing.T) {
	for name, c := range map[string]struct {
		prompter func() doctor.Prompter
		removed  bool
	}{
		"yes":    {prompter: func() doctor.Prompter { return doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true) }, removed: true},
		"keep":   {prompter: func() doctor.Prompter { return &script{answers: []answer{{removeCopy, "no"}, {syncNow, "yes"}}} }},
		"accept": {prompter: func() doctor.Prompter { return &script{answers: []answer{{removeCopy, "yes"}, {syncNow, "yes"}}} }, removed: true},
	} {
		t.Run(name, func(t *testing.T) {
			env, linked, jsonc := ownedShadowCopy(t)
			dotfiles := read(t, linked)
			snapshots := len(listSnapshots(t, env))

			out, _ := run(t, env, c.prompter(), doctor.Options{Yes: name == "yes"})

			if got := !strings.Contains(read(t, jsonc), "example-tracker"); got != c.removed {
				t.Errorf("copy removed %v, want %v:\n%s\n%s", got, c.removed, read(t, jsonc), out)
			}
			if read(t, linked) != dotfiles {
				t.Errorf("the dotfiles file changed:\n%s", read(t, linked))
			}
			if c.removed && len(listSnapshots(t, env)) <= snapshots {
				t.Error("no snapshot was taken before removing the copy")
			}
		})
	}
}

func adoptedShadowCopy(t *testing.T) (paths.Env, string, string) {
	t.Helper()
	env, linked, jsonc := adoptedCopyBesideDotfiles(t)
	items, err := filepath.Glob(filepath.Join(env.LibraryDir(), "mcp", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	changed := false
	for _, path := range items {
		data := read(t, path)
		if strings.Contains(data, "example-tracker") {
			write(t, path, strings.Replace(data, "--verbose", "--loud", 1))
			changed = true
		}
	}
	if !changed {
		t.Fatalf("setup: no library tracker in %v", items)
	}
	return env, linked, jsonc
}

func adoptedCopyBesideDotfiles(t *testing.T) (paths.Env, string, string) {
	t.Helper()
	env := fixtureHome(t)
	config := filepath.Join(env.Home, ".config", "opencode")
	jsonc := filepath.Join(config, "opencode.jsonc")
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jsonc, []byte(dotfilesServers), 0o644); err != nil {
		t.Fatal(err)
	}
	firstRun(t, env)
	dotfiles := filepath.Join(env.Home, "dotfiles", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(dotfiles), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dotfiles, []byte(strings.Replace(dotfilesServers, "--verbose", "--quiet", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(config, "opencode.json")
	if err := os.Symlink(dotfiles, linked); err != nil {
		t.Fatal(err)
	}
	return env, linked, jsonc
}

func managesTracker(t *testing.T, env paths.Env, jsonc string) bool {
	t.Helper()
	m, err := manifest.Load(env.ManifestPath())
	if err != nil {
		t.Fatal(err)
	}
	_, found := m.Get(jsonc, manifest.UnitJSON, "/mcp/servers/tracker")
	return found
}

func TestAdoptedCopyEqualToTheLibraryStaysManagedUntilAsked(t *testing.T) {
	for name, c := range map[string]struct {
		answers []answer
		yes     bool
		managed bool
	}{
		"yes flag":      {yes: true, managed: true},
		"no answer":     {answers: []answer{{syncNow, "yes"}}, managed: true},
		"stop managing": {answers: []answer{{stopManaging, "yes"}, {syncNow, "yes"}}},
	} {
		t.Run(name, func(t *testing.T) {
			env, linked, jsonc := adoptedCopyBesideDotfiles(t)
			before := read(t, jsonc)
			if !managesTracker(t, env, jsonc) {
				t.Fatal("setup: the first run did not adopt the copy")
			}
			s := &script{answers: c.answers}

			var p doctor.Prompter = s
			if c.yes {
				p = doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true)
			}
			out, _ := run(t, env, p, doctor.Options{Yes: c.yes})
			if _, _, err := newEngine(t, env).Sync("", plan.Options{}); err != nil {
				t.Fatal(err)
			}

			if got := managesTracker(t, env, jsonc); got != c.managed {
				t.Errorf("managed %v, want %v:\n%s", got, c.managed, out)
			}
			if read(t, jsonc) != before {
				t.Errorf("the adopted copy changed:\n%s", read(t, jsonc))
			}
			question := stopManaging + " tracker?\n  in " + shown(env, jsonc) + ", opencode\n  The text stays and keeps overriding " + shown(env, linked) + "."
			if !c.yes && !s.wasAsked(question) {
				t.Errorf("questions %v, want %q", s.asked, question)
			}
		})
	}
}

func TestConflictNamesAnAdoptedCopyAsTheUsersOwn(t *testing.T) {
	env, _, jsonc := adoptedShadowCopy(t)

	check, code := run(t, env, &script{}, doctor.Options{Check: true})

	if code != 1 || !strings.Contains(check, "your copy in "+jsonc+", which PromptStor adopted, overrides it") || strings.Contains(check, "PromptStor's copy in") {
		t.Errorf("doctor --check exit %d:\n%s", code, check)
	}
}

func TestDoctorStopsManagingAnAdoptedCopyOnlyWhenAsked(t *testing.T) {
	for name, c := range map[string]struct {
		prompter func() *script
		yes      bool
		released bool
	}{
		"yes flag": {prompter: func() *script { return &script{} }, yes: true},
		"answer":   {prompter: func() *script { return &script{answers: []answer{{stopManaging, "yes"}, {syncNow, "yes"}}} }, released: true},
	} {
		t.Run(name, func(t *testing.T) {
			env, linked, jsonc := adoptedShadowCopy(t)
			before := read(t, jsonc)
			s := c.prompter()

			if c.yes {
				run(t, env, doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true), doctor.Options{Yes: true})
			} else {
				run(t, env, s, doctor.Options{})
				question := "Stop managing tracker?\n  in " + shown(env, jsonc) + ", opencode\n  The text stays and keeps overriding " + shown(env, linked) + "."
				if !s.wasAsked(question) || s.wasAsked(removeCopy) {
					t.Errorf("questions %v, want %q", s.asked, question)
				}
			}

			if read(t, jsonc) != before {
				t.Errorf("the adopted copy changed:\n%s", read(t, jsonc))
			}
			check, _ := run(t, env, &script{}, doctor.Options{Check: true})
			if got := !strings.Contains(check, "which PromptStor adopted"); got != c.released {
				t.Errorf("released %v, want %v:\n%s", got, c.released, check)
			}
		})
	}
}

func TestRemoveCopyQuestionKeepsAPathWithSpaces(t *testing.T) {
	env := fixtureHome(t)
	spaced := filepath.Join(env.Home, "Application Support")
	env.ConfigHome = spaced
	config := filepath.Join(spaced, "opencode")
	jsonc := filepath.Join(config, "opencode.jsonc")
	write(t, jsonc, "{}\n")
	write(t, filepath.Join(env.Home, ".claude.json"), `{"mcpServers":{"tracker":{"type":"stdio","command":"example-tracker","args":["--verbose"],"env":{"MODE":"readonly"}}}}`)
	firstRun(t, env)
	shareWith(t, env, library.KindMCP, "tracker", "opencode")
	dotfiles := filepath.Join(env.Home, "dotfiles", "opencode.json")
	write(t, dotfiles, strings.Replace(dotfilesServers, "--verbose", "--quiet", 1))
	if err := os.Symlink(dotfiles, filepath.Join(config, "opencode.json")); err != nil {
		t.Fatal(err)
	}
	s := &script{answers: []answer{{removeCopy, "no"}}}

	run(t, env, s, doctor.Options{})

	if !s.wasAsked(removeCopy + " of tracker?\n  in " + shown(env, jsonc) + ", opencode\n") {
		t.Errorf("questions %v, want the full path %s", s.asked, jsonc)
	}
}

func TestChangedLoadedServerIsAConflictNotAWrite(t *testing.T) {
	env, dotfiles, linked, jsonc := linkedOpencode(t)
	firstRun(t, env)
	if err := os.WriteFile(dotfiles, []byte(strings.Replace(dotfilesServers, "--verbose", "--quiet", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	before := read(t, jsonc)

	check, code := run(t, env, &script{}, doctor.Options{Check: true})

	if code != 1 || !strings.Contains(check, "conflict: defined in "+linked) {
		t.Errorf("doctor --check exit %d, want a conflict naming %s:\n%s", code, linked, check)
	}
	run(t, env, &script{answers: []answer{{syncNow, "yes"}, {applyChanges, "Apply"}}}, doctor.Options{})
	if got := read(t, jsonc); got != before {
		t.Errorf("opencode.jsonc was written after the conflict:\n%s", got)
	}
}
