package doctor_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antonL95/promptstor/internal/adapter"
	_ "github.com/antonL95/promptstor/internal/adapter/all"
	"github.com/antonL95/promptstor/internal/backup"
	"github.com/antonL95/promptstor/internal/config"
	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/policy"
	"github.com/antonL95/promptstor/internal/testenv"
)

const (
	applyChanges  = "Here is what PromptStor will do"
	syncNow       = "Sync now"
	handEdited    = "changed outside PromptStor"
	keepSecret    = "Keep it anyway?"
	promoteGrant  = "Promote runtime grant"
	acknowledge   = "Acknowledge"
	choosePrimary = "use most"
	whatNow       = "What now?"
	cancel        = "Cancel"
	showChanges   = "Show what would change"
	saveChoices   = "Save my choices"
)

type answer struct{ question, reply string }

type script struct {
	answers []answer
	asked   []string
}

func (s *script) reply(q string) (string, bool) {
	s.asked = append(s.asked, q)
	for _, a := range s.answers {
		if strings.Contains(q, a.question) {
			return a.reply, true
		}
	}
	return "", false
}

func (s *script) Select(q string, opts []string, def int) (int, error) {
	reply, found := s.reply(q)
	if !found && q == whatNow {
		return s.driftMenu(opts), nil
	}
	if !found {
		return def, nil
	}
	if at := slices.Index(opts, reply); at >= 0 {
		return at, nil
	}
	return 0, fmt.Errorf("question %q has no option %q in %v", q, reply, opts)
}

func (s *script) driftMenu(opts []string) int {
	if at := optionStarting(opts, "Decide "); at >= 0 {
		return at
	}
	if slices.ContainsFunc(s.answers, func(a answer) bool { return a == answer{syncNow, "yes"} }) {
		if at := optionStarting(opts, "Sync "); at >= 0 {
			return at
		}
		if at := slices.Index(opts, saveChoices); at >= 0 {
			return at
		}
	}
	return slices.Index(opts, cancel)
}

func optionStarting(opts []string, prefix string) int {
	return slices.IndexFunc(opts, func(opt string) bool { return strings.HasPrefix(opt, prefix) })
}

func (s *script) MultiSelect(q string, opts []string, defs []int) ([]int, error) {
	reply, found := s.reply(q)
	if !found {
		return defs, nil
	}
	var picked []int
	for label := range strings.SplitSeq(reply, ",") {
		at := slices.IndexFunc(opts, func(opt string) bool { return strings.HasPrefix(opt, label) })
		if at < 0 {
			return nil, fmt.Errorf("question %q has no option %q in %v", q, label, opts)
		}
		picked = append(picked, at)
	}
	return picked, nil
}

func (s *script) Confirm(q string, def bool) (bool, error) {
	reply, found := s.reply(q)
	if !found {
		return def, nil
	}
	return reply == "yes", nil
}

func (s *script) Pick(q string, rows []doctor.PickRow) ([]int, error) {
	s.asked = append(s.asked, q)
	chosen := make([]int, len(rows))
	for i, row := range rows {
		chosen[i] = row.Chosen
	}
	return chosen, nil
}

func (s *script) wasAsked(fragment string) bool {
	return slices.ContainsFunc(s.asked, func(q string) bool { return strings.Contains(q, fragment) })
}

func fixtureHome(t *testing.T) paths.Env {
	t.Helper()
	return testenv.Home(t, "testdata/home")
}

func newEngine(t *testing.T, env paths.Env) engine.Engine {
	t.Helper()
	cfg, _, err := config.Load(env.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	acks, err := policy.LoadAcks(env.AcksPath())
	if err != nil {
		t.Fatal(err)
	}
	return engine.Engine{
		Env:      env,
		Config:   cfg,
		Adapters: adapter.All(),
		Acks:     acks,
		Now:      func() time.Time { return time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC) },
	}
}

func run(t *testing.T, env paths.Env, p doctor.Prompter, opt doctor.Options) (string, int) {
	t.Helper()
	var out bytes.Buffer
	code, err := doctor.Run(newEngine(t, env), p, &out, opt)
	if err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}
	return out.String(), code
}

func firstRun(t *testing.T, env paths.Env, answers ...answer) (string, *script) {
	t.Helper()
	return firstRunWith(t, env, doctor.Options{}, answers...)
}

func firstRunWith(t *testing.T, env paths.Env, opt doctor.Options, answers ...answer) (string, *script) {
	t.Helper()
	s := &script{answers: append(answers, answer{applyChanges, "Apply"})}
	out, _ := run(t, env, s, opt)
	return out, s
}

func shown(env paths.Env, path string) string {
	relative, err := filepath.Rel(env.Home, path)
	if err != nil {
		return path
	}
	return "~/" + filepath.ToSlash(relative)
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func libraryItems(t *testing.T, env paths.Env) []library.Item {
	t.Helper()
	items, err := library.LoadLayer(env.LibraryDir(), library.LayerPersonal, library.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func libraryItem(t *testing.T, env paths.Env, kind library.Kind, name string) (library.Item, bool) {
	t.Helper()
	items := libraryItems(t, env)
	at := slices.IndexFunc(items, func(it library.Item) bool { return it.Kind == kind && it.Name == name })
	if at < 0 {
		return library.Item{}, false
	}
	return items[at], true
}

func claudeMD(env paths.Env) string   { return filepath.Join(env.Home, ".claude", "CLAUDE.md") }
func codexMD(env paths.Env) string    { return filepath.Join(env.Home, ".codex", "AGENTS.md") }
func goStyle(env paths.Env) string    { return filepath.Join(env.Home, ".claude", "rules", "Go Style.md") }
func settings(env paths.Env) string   { return filepath.Join(env.Home, ".claude", "settings.json") }
func reviewNote(env paths.Env) string { return filepath.Join(env.Home, "notes", "review.md") }

func checkReport(t *testing.T, env paths.Env) drift.Report {
	t.Helper()
	r, err := drift.Check(newEngine(t, env), "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func findings(r drift.Report, kind drift.FindingKind) []drift.Finding {
	return slices.DeleteFunc(slices.Clone(r.Findings), func(f drift.Finding) bool { return f.Kind != kind })
}

func TestDryRunWritesNothing(t *testing.T) {
	env := fixtureHome(t)
	before := testenv.TreeHash(t, env.Home)
	out, _ := run(t, env, &script{answers: []answer{{applyChanges, "Apply"}}}, doctor.Options{DryRun: true, Details: true})
	if after := testenv.TreeHash(t, env.Home); after != before {
		t.Fatalf("first run --dry-run changed the home\n%s", out)
	}
	if !strings.Contains(out, "Prefer short functions and descriptive names.") {
		t.Errorf("dry run shows no preview:\n%s", out)
	}

	firstRun(t, env)
	write(t, claudeMD(env), strings.Replace(read(t, claudeMD(env)), "before every commit", "twice", 1))
	write(t, filepath.Join(env.LibraryDir(), "permissions", "secrets.yaml"), "promptstor:\n  id: ps_0000000000000000000000DR01\ndeny_paths:\n  - ~/.ssh/**\n")
	before = testenv.TreeHash(t, env.Home)
	s := &script{answers: []answer{{handEdited, "Keep the hand edit (pull it into the library)"}, {promoteGrant, "yes"}, {acknowledge, "yes"}, {syncNow, "yes"}}}
	out, _ = run(t, env, s, doctor.Options{DryRun: true})
	if after := testenv.TreeHash(t, env.Home); after != before {
		t.Fatalf("later run --dry-run changed the home\n%s", out)
	}
	run(t, env, &script{}, doctor.Options{DryRun: true, Check: true})
	if after := testenv.TreeHash(t, env.Home); after != before {
		t.Fatal("--check --dry-run changed the home")
	}
}

func TestFirstRunSnapshotBeforeLibraryWrite(t *testing.T) {
	t.Run("snapshot fails", func(t *testing.T) {
		env := fixtureHome(t)
		write(t, env.BackupDir(), "not a directory")
		before := testenv.TreeHash(t, env.Home)
		var out bytes.Buffer
		s := &script{answers: []answer{{applyChanges, "Apply"}}}
		if _, err := doctor.Run(newEngine(t, env), s, &out, doctor.Options{}); err == nil {
			t.Fatal("doctor went on without a snapshot")
		}
		if after := testenv.TreeHash(t, env.Home); after != before {
			t.Fatal("doctor wrote before the snapshot was taken")
		}
	})
	t.Run("another run holds the lock", func(t *testing.T) {
		env := fixtureHome(t)
		held, err := fsx.Hold(env.LockPath(), 0)
		if err != nil {
			t.Fatal(err)
		}
		defer held.Release()
		var out bytes.Buffer
		s := &script{answers: []answer{{applyChanges, "Apply"}}}
		if _, err := doctor.Run(newEngine(t, env), s, &out, doctor.Options{}); !errors.Is(err, fsx.ErrLocked) {
			t.Fatalf("error %v, want the lock to be refused", err)
		}
		snaps, err := backup.Store{Env: env}.List()
		if err != nil {
			t.Fatal(err)
		}
		if len(snaps) != 0 {
			t.Errorf("a snapshot was taken while another run held the lock: %v", snaps)
		}
	})
	t.Run("snapshot covers every detected tool", func(t *testing.T) {
		env := fixtureHome(t)
		firstRun(t, env)
		snaps, err := backup.Store{Env: env}.List()
		if err != nil {
			t.Fatal(err)
		}
		first := slices.IndexFunc(snaps, func(s backup.Snapshot) bool { return s.Reason == backup.ReasonFirstRun })
		if first < 0 {
			t.Fatalf("no first-run snapshot in %v", snaps)
		}
		snap := snaps[first]
		for _, path := range []string{claudeMD(env), codexMD(env), filepath.Join(env.Home, ".gemini", "settings.json")} {
			if !slices.ContainsFunc(snap.Files, func(f backup.SnapFile) bool { return f.Path == path }) {
				t.Errorf("first-run snapshot lacks %s", path)
			}
		}
		if slices.ContainsFunc(snap.Files, func(f backup.SnapFile) bool { return strings.HasPrefix(f.Path, env.LibraryDir()) }) {
			t.Error("first-run snapshot holds library files, so the library was written first")
		}
		cfg, found, err := config.Load(env.ConfigFile())
		if err != nil || !found {
			t.Fatalf("config not saved: %v", err)
		}
		if cfg.FirstRunSnapshot != snap.ID {
			t.Errorf("config first_run_snapshot = %q, want %q", cfg.FirstRunSnapshot, snap.ID)
		}
		if !slices.Equal(cfg.Tools, []string{"claude-code", "codex", "gemini-cli"}) || cfg.Primary != "claude-code" {
			t.Errorf("config tools %v primary %q", cfg.Tools, cfg.Primary)
		}
	})
}

func TestFirstRunPrimaryWinsOnConflict(t *testing.T) {
	env := fixtureHome(t)
	out, s := firstRunWith(t, env, doctor.Options{Details: true})
	style, found := libraryItem(t, env, library.KindRule, "Style")
	if !found || !strings.Contains(style.Body, "Prefer short functions") {
		t.Fatalf("library Style = %+v", style)
	}
	codex := read(t, codexMD(env))
	if !strings.Contains(codex, "Prefer short functions and descriptive names.") || strings.Contains(codex, "Prefer long functions") {
		t.Errorf("codex AGENTS.md does not follow the primary:\n%s", codex)
	}
	if !strings.Contains(out, "differs") || !strings.Contains(s.asked[len(s.asked)-1], "Different between agents   1 item, Claude Code's version replaces the others") {
		t.Errorf("comparison or summary missing:\n%s\n%v", out, s.asked)
	}
}

func TestFirstRunMovesHandWrittenRulesKeepingOtherText(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	doc := read(t, claudeMD(env))
	for _, kept := range []string{"# Personal instructions", "<laravel-boost-guidelines>\n## Boost\nGenerated by an example tool.\n</laravel-boost-guidelines>"} {
		if !strings.Contains(doc, kept) {
			t.Errorf("CLAUDE.md lost %q:\n%s", kept, doc)
		}
	}
	if n := strings.Count(doc, "Run the full test suite before every commit."); n != 1 {
		t.Errorf("Testing appears %d times in CLAUDE.md:\n%s", n, doc)
	}
	if n := strings.Count(read(t, codexMD(env)), "Read the whole diff before commenting."); n != 1 {
		t.Errorf("Code review appears %d times in codex AGENTS.md", n)
	}
}

func TestImportedFilesAreNeverEdited(t *testing.T) {
	env := fixtureHome(t)
	review := read(t, reviewNote(env))
	firstRun(t, env)
	if read(t, reviewNote(env)) != review {
		t.Error("imported notes/review.md was edited")
	}
	if _, found := libraryItem(t, env, library.KindRule, "Code review"); !found {
		t.Error("rule of the imported file not pulled")
	}
}

func TestFirstRunKeepsImportLinesAndDoesNotDuplicateWhatTheyLoad(t *testing.T) {
	for _, primary := range []string{"claude-code", "codex"} {
		t.Run(primary, func(t *testing.T) {
			env := fixtureHome(t)
			run(t, env, &script{answers: []answer{{applyChanges, "Apply"}}}, doctor.Options{Primary: primary})
			doc := read(t, claudeMD(env))
			if !strings.Contains(doc, "@~/notes/review.md") {
				t.Errorf("import line removed:\n%s", doc)
			}
			if strings.Contains(doc, "Read the whole diff before commenting.") {
				t.Errorf("CLAUDE.md holds a copy of a rule it already imports:\n%s", doc)
			}
			if n := strings.Count(read(t, codexMD(env)), "Read the whole diff before commenting."); n != 1 {
				t.Errorf("Code review appears %d times in codex AGENTS.md", n)
			}
			it, found := libraryItem(t, env, library.KindRule, "Code review")
			if !found || !slices.Equal(it.Targets.Exclude, []string{"claude-code"}) {
				t.Errorf("Code review %v excludes %v, want claude-code, which imports it", found, it.Targets.Exclude)
			}
		})
	}
}

func TestSymlinkedToolFileIsNotAdoptedButRulesArePulled(t *testing.T) {
	env := fixtureHome(t)
	dotfiles := filepath.Join(env.Home, "dotfiles", "CLAUDE.md")
	write(t, dotfiles, read(t, claudeMD(env)))
	if err := os.Remove(claudeMD(env)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../dotfiles/CLAUDE.md", claudeMD(env)); err != nil {
		t.Fatal(err)
	}
	before := testenv.TreeHash(t, filepath.Join(env.Home, "dotfiles"))
	review := read(t, reviewNote(env))
	out, _ := firstRunWith(t, env, doctor.Options{Details: true})
	side := filepath.Join(env.Home, ".claude", "rules", "promptstor.md")
	if !strings.Contains(out, "wrote "+shown(env, side)) || strings.Contains(out, "wrote "+shown(env, claudeMD(env))) {
		t.Errorf("shared rules did not go to the side file:\n%s", out)
	}
	if shared := read(t, side); !strings.Contains(shared, "## Commits") || strings.Contains(shared, "Prefer short functions") {
		t.Errorf("side file should hold only the rules the symlinked file lacks:\n%s", shared)
	}
	if testenv.TreeHash(t, filepath.Join(env.Home, "dotfiles")) != before || read(t, reviewNote(env)) != review {
		t.Error("doctor edited a file behind the symlink")
	}
	for _, name := range []string{"Testing", "Style", "Code review"} {
		if _, found := libraryItem(t, env, library.KindRule, name); !found {
			t.Errorf("%s not pulled", name)
		}
	}
	if codex := read(t, codexMD(env)); !strings.Contains(codex, "Prefer short functions and descriptive names.") {
		t.Errorf("pulled rules not synced to codex:\n%s", codex)
	}
}

func TestProjectFirstRun(t *testing.T) {
	env := fixtureHome(t)
	root := testenv.Home(t, "testdata/project").Home
	agents := filepath.Join(root, "AGENTS.md")
	claude := filepath.Join(root, "CLAUDE.md")
	s := &script{answers: []answer{{applyChanges, "Apply"}}}
	out, _ := run(t, env, s, doctor.Options{Project: root})
	layer, err := library.LoadLayer(filepath.Join(root, ".promptstor"), library.LayerProject, library.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, it := range layer {
		names[it.Name] = true
	}
	if !names["Build"] || !names["Claude only"] {
		t.Fatalf("project layer holds %v\n%s", names, out)
	}
	if _, found := libraryItem(t, env, library.KindRule, "Build"); found {
		t.Error("project rule written to the personal layer")
	}
	doc := read(t, agents)
	if !strings.Contains(doc, "# Example service") || strings.Count(doc, "Run make build before pushing.") != 1 || !strings.Contains(doc, "<!-- promptstor:begin -->") {
		t.Errorf("project AGENTS.md:\n%s", doc)
	}
	if n := strings.Count(read(t, claude)+doc, "Use plan mode for large changes."); n != 1 || !strings.Contains(doc, "Use plan mode for large changes.") {
		t.Errorf("Claude only rule appears %d times in CLAUDE.md and AGENTS.md, want once, shared through AGENTS.md:\n%s\n%s", n, read(t, claude), doc)
	}
	snaps, err := backup.Store{Env: env}.List()
	if err != nil {
		t.Fatal(err)
	}
	first := slices.IndexFunc(snaps, func(s backup.Snapshot) bool { return s.Reason == backup.ReasonFirstRun })
	if first < 0 || !slices.ContainsFunc(snaps[first].Files, func(f backup.SnapFile) bool { return f.Path == agents }) {
		t.Error("first-run snapshot lacks the project AGENTS.md")
	}
}

func TestFirstRunNeverDeletesAnOriginalTheAgentAlreadyLoads(t *testing.T) {
	env := fixtureHome(t)
	original := read(t, goStyle(env))
	naming := filepath.Join(env.Home, ".claude", "rules", "Naming.md")
	write(t, naming, "## Naming\n\nUse full words in names.\n")
	folder := filepath.Join(env.Home, ".claude", "skills", "Deploy Steps")
	write(t, filepath.Join(folder, "SKILL.md"), "---\nname: deploy-steps\ndescription: Deploy the preview\n---\nDeploy the preview.\n")
	credential := filepath.Join(folder, "token.json")
	write(t, credential, "{}\n")

	firstRun(t, env)

	if read(t, goStyle(env)) != original || !exists(naming) || !exists(credential) {
		t.Fatal("an original the agent loads was deleted or changed")
	}
	for _, path := range []string{filepath.Join(env.Home, ".claude", "rules", "go-style.md"), filepath.Join(env.Home, ".claude", "skills", "deploy-steps")} {
		if exists(path) {
			t.Errorf("%s written beside the original claude-code already loads", path)
		}
	}
	if strings.Contains(read(t, claudeMD(env)), "Use full words in names.") {
		t.Errorf("CLAUDE.md holds a copy of Naming.md:\n%s", read(t, claudeMD(env)))
	}
	codex := read(t, codexMD(env))
	for _, shared := range []string{"Use full words in names."} {
		if !strings.Contains(codex, shared) {
			t.Errorf("codex AGENTS.md lacks %q:\n%s", shared, codex)
		}
	}
	for _, name := range []string{"Go Style", "Naming"} {
		it, found := libraryItem(t, env, library.KindRule, name)
		if !found || !slices.Equal(it.Targets.Exclude, []string{"claude-code"}) {
			t.Errorf("%s %v excludes %v, want claude-code", name, found, it.Targets.Exclude)
		}
	}
}

func TestFirstRunTurnsOnGuardsAndMCPWithoutAsking(t *testing.T) {
	env := fixtureHome(t)
	_, s := firstRun(t, env)
	if len(s.asked) != 2 || s.asked[0] != "Which agent do you use most?\nPromptStor gathers the rules, skills and commands of every agent into one library and gives the whole library back to each of them. When two agents have different versions of the same item, this one's version is used." || !strings.HasPrefix(s.asked[1], applyChanges) {
		t.Errorf("questions asked: %v", s.asked)
	}
	cfg, _, err := config.Load(env.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.EditGuards || !cfg.RegisterMCP {
		t.Errorf("edit guards %v, register MCP %v", cfg.EditGuards, cfg.RegisterMCP)
	}
}

func TestSymlinkedRulesFileGetsSideFile(t *testing.T) {
	env := fixtureHome(t)
	behind := read(t, filepath.Join(env.Home, "notes", "gemini.md"))
	out, _ := firstRunWith(t, env, doctor.Options{Details: true})
	side := filepath.Join(env.Home, ".gemini", "promptstor.md")
	if !strings.Contains(out, "wrote "+shown(env, side)) {
		t.Errorf("output lacks the side file:\n%s", out)
	}
	shared := read(t, side)
	if !strings.Contains(shared, "## Style") || strings.Contains(shared, "Run the full test suite") {
		t.Errorf("side file should hold the shared rules the symlinked file lacks:\n%s", shared)
	}
	if settings := read(t, filepath.Join(env.Home, ".gemini", "settings.json")); !strings.Contains(settings, `"promptstor.md"`) || !strings.Contains(settings, `"GEMINI.md"`) {
		t.Errorf("settings do not load the side file:\n%s", settings)
	}
	if read(t, filepath.Join(env.Home, "notes", "gemini.md")) != behind {
		t.Error("doctor edited the file behind a symlink")
	}
}

func TestCodexHooksTrustNote(t *testing.T) {
	env := fixtureHome(t)
	var out bytes.Buffer
	opt := doctor.Options{Reconfigure: func(cfg config.Config) (engine.Engine, error) {
		e := newEngine(t, env)
		e.Config = cfg
		if cfg.EditGuards {
			e.Builtins = []library.Item{library.EditGuard(adapter.Codex, "/opt/example/promptstor")}
		}
		return e, nil
	}}
	s := &script{answers: []answer{{applyChanges, "Apply"}}}
	if _, err := doctor.Run(newEngine(t, env), s, &out, opt); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "Codex skips changed hooks until you trust them again in /hooks") {
		t.Errorf("codex trust note missing:\n%s", out.String())
	}
}

func TestHandEditPullUpdatesLibrary(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	write(t, claudeMD(env), strings.Replace(read(t, claudeMD(env)), "Run the full test suite before every commit.", "Run the full test suite twice.", 1))
	s := &script{answers: []answer{{handEdited, "Keep the hand edit (pull it into the library)"}, {syncNow, "yes"}}}
	run(t, env, s, doctor.Options{})
	testing, _ := libraryItem(t, env, library.KindRule, "Testing")
	if !strings.Contains(testing.Body, "twice") {
		t.Fatalf("library Testing = %q", testing.Body)
	}
	if !strings.Contains(read(t, codexMD(env)), "Run the full test suite twice.") {
		t.Error("pulled edit not synced to codex")
	}
	if edits := findings(checkReport(t, env), drift.KindHandEdit); len(edits) > 0 {
		t.Errorf("hand edits left: %v", edits)
	}
}

func TestHandEditNeverDecidedSilently(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	edited := strings.Replace(read(t, claudeMD(env)), "Run the full test suite before every commit.", "Run the full test suite twice.", 1)
	write(t, claudeMD(env), edited)
	s := &script{}
	out, _ := run(t, env, s, doctor.Options{Yes: true})
	if !s.wasAsked(handEdited) {
		t.Fatalf("hand edit not offered: %v", s.asked)
	}
	if read(t, claudeMD(env)) != edited {
		t.Errorf("hand edit overwritten without a decision:\n%s", out)
	}
	testing, _ := libraryItem(t, env, library.KindRule, "Testing")
	if strings.Contains(testing.Body, "twice") {
		t.Error("hand edit pulled without a decision")
	}

	yes := doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true)
	if _, code := run(t, env, yes, doctor.Options{Yes: true}); code != 1 || read(t, claudeMD(env)) != edited {
		t.Errorf("--yes exit %d, want the block kept:\n%s", code, read(t, claudeMD(env)))
	}

	s = &script{answers: []answer{{handEdited, "Overwrite with the library"}, {syncNow, "yes"}}}
	overwritten, _ := run(t, env, s, doctor.Options{})
	if strings.Contains(read(t, claudeMD(env)), "twice") {
		t.Errorf("overwrite kept the hand edit:\n%s", overwritten)
	}
	if strings.Contains(overwritten, "overwriting a hand edit") {
		t.Errorf("the old warning is still printed:\n%s", overwritten)
	}
}

func TestHandEditedFileBeingRemovedIsKeptOrRemovedOnRequest(t *testing.T) {
	for name, c := range map[string]struct {
		reply   string
		removed bool
	}{
		"keep":   {reply: "Keep the hand edit (stop managing it)"},
		"remove": {reply: "Remove it anyway", removed: true},
	} {
		t.Run(name, func(t *testing.T) {
			env := fixtureHome(t)
			firstRun(t, env)
			skill := filepath.Join(env.Home, ".agents", "skills", "release-notes", "SKILL.md")
			edited := read(t, skill) + "Edited by hand.\n"
			write(t, skill, edited)
			if err := os.RemoveAll(filepath.Join(env.LibraryDir(), "skills", "release-notes")); err != nil {
				t.Fatal(err)
			}
			s := &script{answers: []answer{{handEdited, c.reply}, {syncNow, "yes"}}}

			out, _ := run(t, env, s, doctor.Options{})

			_, err := os.Stat(skill)
			if gone := os.IsNotExist(err); gone != c.removed {
				t.Fatalf("removed %v, want %v:\n%s", gone, c.removed, out)
			}
			if !c.removed && read(t, skill) != edited {
				t.Errorf("the kept file changed:\n%s", read(t, skill))
			}
			if edits := findings(checkReport(t, env), drift.KindHandEdit); len(edits) > 0 {
				t.Errorf("still reported as edited by hand: %v", edits)
			}
		})
	}
}

func TestKeepingAHandEditWithASecretAsksFirst(t *testing.T) {
	const secretLine = "Use API_TOKEN=fixture-literal-value-0000 for the staging checks."
	for name, keep := range map[string]bool{"declined": false, "accepted": true} {
		t.Run(name, func(t *testing.T) {
			env := fixtureHome(t)
			firstRun(t, env)
			edited := strings.Replace(read(t, claudeMD(env)), "Run the full test suite before every commit.", "Run the full test suite before every commit.\n"+secretLine, 1)
			write(t, claudeMD(env), edited)
			reply := "no"
			if keep {
				reply = "yes"
			}
			s := &script{answers: []answer{{handEdited, "Keep the hand edit (pull it into the library)"}, {keepSecret, reply}, {syncNow, "yes"}}}

			out, code := run(t, env, s, doctor.Options{})

			if !s.wasAsked(keepSecret) || !strings.Contains(out, "looks like it holds a secret") {
				t.Fatalf("no secret warning or question: %v\n%s", s.asked, out)
			}
			if strings.Contains(out, "fixture-literal-value-0000") {
				t.Errorf("the secret value was printed:\n%s", out)
			}
			testing, _ := libraryItem(t, env, library.KindRule, "Testing")
			if pulled := strings.Contains(testing.Body, "API_TOKEN"); pulled != keep {
				t.Errorf("pulled %v, want %v (exit %d)", pulled, keep, code)
			}
			if !keep && code != 1 {
				t.Errorf("declined keep exit %d, want 1 with the block left in place", code)
			}
			if read(t, claudeMD(env)) != edited {
				t.Errorf("the hand edited file changed:\n%s", read(t, claudeMD(env)))
			}
			if !keep {
				return
			}
			if !slices.Equal(testing.Targets.Include, []string{adapter.ClaudeCode}) {
				t.Errorf("targets %v, want only claude-code", testing.Targets.Include)
			}
			if strings.Contains(read(t, codexMD(env)), "API_TOKEN") {
				t.Errorf("the secret spread to codex:\n%s", read(t, codexMD(env)))
			}
			if !strings.Contains(out, shown(env, claudeMD(env))) || !strings.Contains(out, shown(env, filepath.Join(env.LibraryDir(), "rules"))) {
				t.Errorf("the warning does not name the files the text goes to:\n%s", out)
			}
			if !strings.Contains(out, "codex loses this rule; its section is removed on the next sync") {
				t.Errorf("the warning does not say which tools lose the rule:\n%s", out)
			}
			codex := read(t, codexMD(env))
			if !strings.Contains(codex, "Read the whole diff before commenting.") || !strings.Contains(codex, "Prefer short functions") {
				t.Errorf("rules without the secret were narrowed too:\n%s", codex)
			}
			for _, name := range []string{"Code review", "Style"} {
				if other, _ := libraryItem(t, env, library.KindRule, name); len(other.Targets.Include) != 0 {
					t.Errorf("%s targets %v, want unchanged", name, other.Targets.Include)
				}
			}
		})
	}
}

func TestKeepingAServerEditWithASecretMovesItToAReference(t *testing.T) {
	env := fixtureHome(t)
	state := filepath.Join(env.Home, ".claude.json")
	write(t, state, `{"mcpServers": {"tracker": {"type": "stdio", "command": "example-tracker", "args": ["--verbose"]}}}`+"\n")
	firstRun(t, env)
	write(t, state, strings.Replace(read(t, state), `"args": ["--verbose"]`, `"args": ["--verbose"], "env": {"API_TOKEN": "fixture-literal-value-0006"}`, 1))
	if !strings.Contains(read(t, state), "fixture-literal-value-0006") {
		t.Fatalf("setup: %s", read(t, state))
	}
	s := &script{answers: []answer{{handEdited, "Keep the hand edit (pull it into the library)"}, {syncNow, "yes"}}}

	out, code := run(t, env, s, doctor.Options{})

	if code != 0 || !strings.Contains(out, "moved to a reference") || !strings.Contains(out, "TRACKER_API_TOKEN") {
		t.Errorf("exit %d, want the reference explained:\n%s", code, out)
	}
	if strings.Contains(out, "fixture-literal-value-0006") || strings.Contains(read(t, state), "fixture-literal-value-0006") {
		t.Errorf("the literal is still printed or on disk:\n%s\n%s", out, read(t, state))
	}
	if !strings.Contains(read(t, state), "${TRACKER_API_TOKEN}") {
		t.Errorf("the file does not use the reference:\n%s", read(t, state))
	}
	var tracker library.Item
	for _, it := range libraryItems(t, env) {
		if it.Kind == library.KindMCP && it.Name == "tracker" {
			tracker = it
		}
	}
	if tracker.MCP == nil || tracker.MCP.Env["API_TOKEN"].Ref != "env:TRACKER_API_TOKEN" {
		t.Errorf("library server %+v", tracker.MCP)
	}
	if edits := findings(checkReport(t, env), drift.KindHandEdit); len(edits) > 0 {
		t.Errorf("still edited by hand: %v", edits)
	}
}

func TestMovedHeaderSecretsGetAVariablePerServer(t *testing.T) {
	env := fixtureHome(t)
	state := filepath.Join(env.Home, ".claude.json")
	write(t, state, `{"mcpServers": {`+
		`"tracker": {"type": "http", "url": "https://tracker.example.com/mcp"}, `+
		`"docs": {"type": "http", "url": "https://docs.example.com/mcp"}, `+
		`"other": {"type": "stdio", "command": "example-other", "env": {"TOKEN": "${TRACKER_AUTHORIZATION}"}}}}`+"\n")
	firstRun(t, env)
	edited := read(t, state)
	for _, host := range []string{"tracker", "docs"} {
		edited = strings.Replace(edited, `"url": "https://`+host+`.example.com/mcp"`, `"url": "https://`+host+`.example.com/mcp", "headers": {"Authorization": "Bearer fixture-`+host+`-0007"}`, 1)
	}
	write(t, state, edited)
	s := &script{answers: []answer{{handEdited, "Keep the hand edit (pull it into the library)"}, {syncNow, "yes"}}}

	out, _ := run(t, env, s, doctor.Options{})

	refs := map[string]string{}
	for _, it := range libraryItems(t, env) {
		if it.Kind == library.KindMCP && it.MCP != nil {
			refs[it.Name] = it.MCP.Headers["Authorization"].Ref
		}
	}
	if refs["tracker"] != "env:TRACKER_AUTHORIZATION_2" || refs["docs"] != "env:DOCS_AUTHORIZATION" {
		t.Errorf("references %v:\n%s", refs, out)
	}
	if !strings.Contains(out, "holds the whole header value") {
		t.Errorf("no note that the variable holds the whole header value:\n%s", out)
	}
	if strings.Contains(out, "fixture-tracker-0007") || strings.Contains(read(t, state), "fixture-docs-0007") {
		t.Errorf("a literal was printed or left on disk:\n%s", out)
	}
}

func TestKeepingASkillFileWithASecretAsksFirst(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	write(t, filepath.Join(env.LibraryDir(), "skills", "release-notes", "scripts", "run.sh"), "#!/bin/sh\n./deploy\n")
	run(t, env, &script{answers: []answer{{syncNow, "yes"}}}, doctor.Options{})
	helper := filepath.Join(env.Home, ".claude", "skills", "release-notes", "scripts", "run.sh")
	if !strings.Contains(read(t, helper), "./deploy") {
		t.Fatalf("setup: %s", read(t, helper))
	}
	write(t, helper, "#!/bin/sh\nAPI_TOKEN=fixture-literal-value-0002 ./deploy\n")
	s := &script{answers: []answer{{handEdited, "Keep the hand edit (pull it into the library)"}, {keepSecret, "no"}, {syncNow, "yes"}}}

	out, _ := run(t, env, s, doctor.Options{})

	if !s.wasAsked(keepSecret) || strings.Contains(out, "fixture-literal-value-0002") {
		t.Errorf("questions %v:\n%s", s.asked, out)
	}
	if strings.Contains(read(t, filepath.Join(env.LibraryDir(), "skills", "release-notes", "scripts", "run.sh")), "API_TOKEN") {
		t.Error("the skill file with the secret was pulled without consent")
	}
}

func TestKeepingAProjectHandEditWithASecretIsRefused(t *testing.T) {
	env := fixtureHome(t)
	root := testenv.Home(t, "testdata/project").Home
	run(t, env, &script{answers: []answer{{applyChanges, "Apply"}}}, doctor.Options{Project: root})
	agents := filepath.Join(root, "AGENTS.md")
	if !strings.Contains(read(t, agents), "Use plan mode for large changes.") {
		t.Fatalf("setup: %s", read(t, agents))
	}
	edited := strings.Replace(read(t, agents), "Use plan mode for large changes.", "Use plan mode for large changes.\nUse API_TOKEN=fixture-literal-value-0001 for the staging checks.", 1)
	write(t, agents, edited)
	layer := filepath.Join(root, ".promptstor")
	before := testenv.TreeHash(t, layer)
	s := &script{answers: []answer{{handEdited, "Keep the hand edit (pull it into the library)"}, {keepSecret, "yes"}, {syncNow, "yes"}}}

	out, code := run(t, env, s, doctor.Options{Project: root})

	if code != 1 || !strings.Contains(out, "move the secret to an env variable first") || s.wasAsked(keepSecret) {
		t.Errorf("exit %d, questions %v:\n%s", code, s.asked, out)
	}
	if testenv.TreeHash(t, layer) != before {
		t.Error("the project library changed")
	}
	if read(t, agents) != edited {
		t.Errorf("the hand edited file changed:\n%s", read(t, agents))
	}
	if strings.Contains(out, "fixture-literal-value-0001") {
		t.Errorf("the secret value was printed:\n%s", out)
	}
}

func TestKeepingAHandEditPullsStructuredItems(t *testing.T) {
	for name, c := range map[string]struct {
		path     func(env paths.Env) string
		from, to string
		kind     library.Kind
		pulled   func(it library.Item) bool
	}{
		"mcp server": {
			path: func(env paths.Env) string { return filepath.Join(env.Home, ".claude.json") },
			from: `"--verbose"`, to: `"--quiet"`,
			kind:   library.KindMCP,
			pulled: func(it library.Item) bool { return it.MCP != nil && slices.Equal(it.MCP.Args, []string{"--quiet"}) },
		},
		"hook": {
			path: settings,
			from: `"timeout": 30`, to: `"timeout": 45`,
			kind: library.KindHook,
			pulled: func(it library.Item) bool {
				return strings.Contains(fmt.Sprint(it.Native[adapter.ClaudeCode]), "45")
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := fixtureHome(t)
			write(t, filepath.Join(env.Home, ".claude.json"), `{"mcpServers": {"tracker": {"type": "stdio", "command": "example-tracker", "args": ["--verbose"]}}}`+"\n")
			write(t, settings(env), `{"hooks": {"PreToolUse": [{"matcher": "Edit", "hooks": [{"type": "command", "command": "/opt/example/guard.sh", "timeout": 30}]}]}}`+"\n")
			firstRun(t, env)
			path := c.path(env)
			if !strings.Contains(read(t, path), c.from) {
				t.Fatalf("setup: %s lacks %s:\n%s", path, c.from, read(t, path))
			}
			edited := strings.Replace(read(t, path), c.from, c.to, 1)
			write(t, path, edited)
			s := &script{answers: []answer{{handEdited, "Keep the hand edit (pull it into the library)"}, {syncNow, "yes"}}}

			out, code := run(t, env, s, doctor.Options{})

			if code != 0 || !s.wasAsked(handEdited) {
				t.Fatalf("exit %d, questions %v:\n%s", code, s.asked, out)
			}
			if !strings.Contains(read(t, path), c.to) {
				t.Errorf("the kept edit was overwritten:\n%s", read(t, path))
			}
			found := false
			for _, it := range libraryItems(t, env) {
				found = found || it.Kind == c.kind && c.pulled(it)
			}
			if !found {
				t.Errorf("the hand edit is not in the library:\n%s", out)
			}
			if edits := findings(checkReport(t, env), drift.KindHandEdit); len(edits) > 0 {
				t.Errorf("still edited by hand after keeping it: %v", edits)
			}
		})
	}
}

func TestRuntimeGrantPromotion(t *testing.T) {
	env := fixtureHome(t)
	root := testenv.Home(t, "testdata/project").Home
	local := filepath.Join(root, ".claude", "settings.local.json")
	write(t, local, "{\n  \"permissions\": {\n    \"allow\": [\"Bash(make lint)\"]\n  }\n}\n")
	run(t, env, &script{answers: []answer{{applyChanges, "Apply"}}}, doctor.Options{Project: root})
	projectReport := func() drift.Report {
		r, err := drift.Check(newEngine(t, env), root)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	grants := findings(projectReport(), drift.KindRuntimeGrant)
	if len(grants) != 1 || grants[0].Name != "Bash(make lint)" {
		t.Fatalf("runtime grants before promotion: %v", grants)
	}
	s := &script{answers: []answer{{promoteGrant, "yes"}, {syncNow, "yes"}}}
	run(t, env, s, doctor.Options{Project: root})
	layer, err := library.LoadLayer(filepath.Join(root, ".promptstor"), library.LayerProject, library.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var promoted []any
	for _, it := range layer {
		native, _ := it.Native[adapter.ClaudeCode].(map[string]any)
		if it.Kind == library.KindPermission && native != nil {
			promoted, _ = native["allow"].([]any)
		}
	}
	if !slices.Contains(promoted, any("Bash(make lint)")) {
		t.Fatalf("no project permission item allows the grant: %v", layer)
	}
	if grants := findings(projectReport(), drift.KindRuntimeGrant); len(grants) > 0 {
		t.Errorf("runtime grants after promotion: %v", grants)
	}
	if !strings.Contains(read(t, filepath.Join(root, ".claude", "settings.json")), "Bash(make lint)") {
		t.Error("the promoted grant is not in the project settings")
	}
	if !strings.Contains(read(t, local), "Bash(make lint)") {
		t.Error("grant removed from settings.local.json")
	}
}

func TestMainSettingsAllowRulesAreNotRuntimeGrants(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	if grants := findings(checkReport(t, env), drift.KindRuntimeGrant); len(grants) != 0 {
		t.Errorf("allow rules in settings.json reported as runtime grants: %v", grants)
	}
	if !strings.Contains(read(t, settings(env)), "Bash(git status)") {
		t.Error("the allow rule was removed from settings.json")
	}
}

func TestAcknowledgementSaved(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	write(t, filepath.Join(env.LibraryDir(), "permissions", "secrets.yaml"), "promptstor:\n  id: ps_0000000000000000000000DR01\ndeny_paths:\n  - ~/.ssh/**\n")
	acks := findings(checkReport(t, env), drift.KindAckRequired)
	if len(acks) == 0 {
		t.Fatal("fixture needs an acknowledgement")
	}
	s := &script{answers: []answer{{acknowledge, "yes"}, {syncNow, "yes"}}}
	run(t, env, s, doctor.Options{})
	saved, err := policy.LoadAcks(env.AcksPath())
	if err != nil {
		t.Fatal(err)
	}
	given := slices.DeleteFunc(slices.Clone(saved.List), func(a policy.Ack) bool { return a.ItemID != "ps_0000000000000000000000DR01" })
	if len(given) != len(acks) || given[0].Hash == "" {
		t.Fatalf("acks %+v, want one per %v", saved.List, acks)
	}
	if left := findings(checkReport(t, env), drift.KindAckRequired); len(left) > 0 {
		t.Errorf("still to acknowledge: %v", left)
	}
}

type notifier struct{ reports []drift.Report }

func (n *notifier) Notify(_ paths.Env, r drift.Report) error {
	n.reports = append(n.reports, r)
	return nil
}

func TestCheckExitCodes(t *testing.T) {
	env := fixtureHome(t)
	var out bytes.Buffer
	if code, err := doctor.Run(newEngine(t, env), &script{}, &out, doctor.Options{Check: true}); code != 2 || err == nil {
		t.Errorf("check before the first run: code %d, err %v", code, err)
	}
	firstRun(t, env)
	n := &notifier{}
	if _, code := run(t, env, &script{}, doctor.Options{Check: true, Notify: true, Notifier: n}); code != 0 {
		t.Errorf("clean check exit %d", code)
	}
	write(t, claudeMD(env), strings.Replace(read(t, claudeMD(env)), "before every commit", "twice", 1))
	s := &script{}
	out2, code := run(t, env, s, doctor.Options{Check: true, Notify: true, Notifier: n})
	if code != 1 {
		t.Errorf("drift check exit %d:\n%s", code, out2)
	}
	if len(s.asked) > 0 {
		t.Errorf("--check asked %v", s.asked)
	}
	last, found, err := drift.ReadLastCheck(env)
	if err != nil || !found || last.Clean {
		t.Errorf("last check %+v found %v err %v", last, found, err)
	}
	if len(n.reports) != 2 || n.reports[1].Clean() {
		t.Errorf("notifier saw %d reports", len(n.reports))
	}
}

func TestNoTTYWithoutYesFails(t *testing.T) {
	var out bytes.Buffer
	p := doctor.LinePrompter(strings.NewReader("1\n"), &out, false, false)
	if _, err := p.Select("Which tool?", []string{"claude-code", "codex"}, 0); err == nil || err.Error() != "doctor needs a terminal or --yes" {
		t.Errorf("select without a terminal: %v", err)
	}
	if _, err := p.Confirm("Apply?", true); err == nil {
		t.Error("confirm without a terminal succeeded")
	}
	env := fixtureHome(t)
	before := testenv.TreeHash(t, env.Home)
	if _, err := doctor.Run(newEngine(t, env), p, &out, doctor.Options{}); err == nil {
		t.Error("doctor ran without a terminal or --yes")
	}
	if testenv.TreeHash(t, env.Home) != before {
		t.Error("doctor wrote before failing")
	}
	yes := doctor.LinePrompter(strings.NewReader(""), &out, false, true)
	if got, err := yes.Select("Which tool?", []string{"claude-code", "codex"}, 1); err != nil || got != 1 {
		t.Errorf("--yes select = %d, %v", got, err)
	}
}

func TestLinePrompterAcceptsNumberOrLabel(t *testing.T) {
	var out bytes.Buffer
	p := doctor.LinePrompter(strings.NewReader("2\ncodex\n\nnope\n1\ny\n1,3\n"), &out, true, false)
	for _, want := range []int{1, 1, 0} {
		got, err := p.Select("Which tool?", []string{"claude-code", "codex"}, 0)
		if err != nil || got != want {
			t.Fatalf("select = %d, %v; want %d", got, err, want)
		}
	}
	if got, err := p.Select("Which tool?", []string{"claude-code", "codex"}, 1); err != nil || got != 0 {
		t.Errorf("select after a bad answer = %d, %v", got, err)
	}
	if ok, err := p.Confirm("Apply?", false); err != nil || !ok {
		t.Errorf("confirm = %v, %v", ok, err)
	}
	if got, err := p.MultiSelect("Tools?", []string{"a", "b", "c"}, nil); err != nil || !slices.Equal(got, []int{0, 2}) {
		t.Errorf("multi select = %v, %v", got, err)
	}
	if !strings.Contains(out.String(), "  1) claude-code\n  2) codex\n") {
		t.Errorf("options not numbered:\n%s", out.String())
	}
	if _, err := p.Confirm("Again?", false); !errors.Is(err, doctor.ErrNoAnswer) {
		t.Errorf("confirm at end of input: %v", err)
	}
}

func TestForeignImporterPluginsWarned(t *testing.T) {
	env := fixtureHome(t)
	write(t, filepath.Join(env.Home, ".gemini", "antigravity", "settings.json"), "{}\n")
	write(t, filepath.Join(env.Home, ".gemini", "config", "plugins", "example-plugin", "plugin.json"), "{}\n")
	out, _ := run(t, env, &script{}, doctor.Options{DryRun: true, Yes: true})
	if !strings.Contains(out, "Antigravity imported plugins may duplicate PromptStor items and hold secrets in plain text") {
		t.Errorf("plugin warning missing:\n%s", out)
	}
}
