package doctor

import (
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
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/testenv"
)

var errAsked = errors.New("asked a question")

type onlyPrimary struct{ asked []string }

func (p *onlyPrimary) Select(q string, _ []string, def int) (int, error) {
	if q == questionPrimary {
		return def, nil
	}
	p.asked = append(p.asked, q)
	return 0, fmt.Errorf("%w: %s", errAsked, q)
}

func (p *onlyPrimary) MultiSelect(q string, _ []string, _ []int) ([]int, error) {
	p.asked = append(p.asked, q)
	return nil, fmt.Errorf("%w: %s", errAsked, q)
}

func (p *onlyPrimary) Confirm(q string, _ bool) (bool, error) {
	p.asked = append(p.asked, q)
	return false, fmt.Errorf("%w: %s", errAsked, q)
}

func (p *onlyPrimary) Pick(q string, _ []PickRow) ([]int, error) {
	p.asked = append(p.asked, q)
	return nil, fmt.Errorf("%w: %s", errAsked, q)
}

var fiveAgents = []string{adapter.Antigravity, adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI, adapter.OpenCode}

func fiveAgentHome(t *testing.T) paths.Env {
	t.Helper()
	return testenv.Home(t, "testdata/sandbox/home")
}

func addFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendFile(t *testing.T, path, content string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	addFile(t, path, string(data)+content)
}

func decideIn(t *testing.T, env paths.Env, p Prompter, primary string) (*firstRunChoices, *firstRunState) {
	t.Helper()
	return decideAfter(t, env, p, primary, func(*firstRunState) {})
}

func decideAfter(t *testing.T, env paths.Env, p Prompter, primary string, prepare func(*firstRunState)) (*firstRunChoices, *firstRunState) {
	t.Helper()
	e := engine.Engine{
		Env:      env,
		Adapters: adapter.All(),
		Now:      func() time.Time { return time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC) },
	}
	d := &doctor{e: e, p: p, w: &writer{w: io.Discard}, opt: Options{Primary: primary}}
	s := &firstRunState{found: d.detect()}
	if err := d.discover(s); err != nil {
		t.Fatal(err)
	}
	prepare(s)
	choices, err := d.decide(s)
	if err != nil {
		t.Fatal(err)
	}
	return choices, s
}

func findChoice(t *testing.T, c *firstRunChoices, kind library.Kind, name string) *choice {
	t.Helper()
	for _, ch := range c.items {
		if ch.cand.it.Kind == kind && ch.cand.it.Name == name {
			return ch
		}
	}
	var names []string
	for _, ch := range c.items {
		names = append(names, string(ch.cand.it.Kind)+" "+ch.cand.it.Name)
	}
	t.Fatalf("no choice for %s %q in %v", kind, name, names)
	return nil
}

func permissionChoices(c *firstRunChoices, match func(*library.PortablePermission) bool) []*choice {
	var out []*choice
	for _, ch := range c.items {
		if ch.cand.it.Kind == library.KindPermission && ch.cand.it.Portable != nil && match(ch.cand.it.Portable) {
			out = append(out, ch)
		}
	}
	return out
}

func TestDecideSharesRulesSkillsCommandsAndDenies(t *testing.T) {
	env := fiveAgentHome(t)
	appendFile(t, filepath.Join(env.Home, ".claude", "CLAUDE.md"), "\n## Reviews\n\nAsk for a second reviewer on large changes.\n")
	addFile(t, filepath.Join(env.Home, ".codex", "skills", "lint-check", "SKILL.md"), "---\nname: lint-check\ndescription: Run the linters.\n---\nRun every linter the project configures.\n")

	c, _ := decideIn(t, env, &onlyPrimary{}, adapter.ClaudeCode)

	if !slices.Equal(c.tools, fiveAgents) {
		t.Fatalf("tools %v, want every installed agent %v", c.tools, fiveAgents)
	}
	for _, it := range []struct {
		kind library.Kind
		name string
	}{
		{library.KindRule, "Reviews"},
		{library.KindRule, "Commits"},
		{library.KindSkill, "lint-check"},
		{library.KindSkill, "release-notes"},
		{library.KindCommand, "review"},
	} {
		ch := findChoice(t, c, it.kind, it.name)
		if ch.group != GroupShared {
			t.Errorf("%s %q group %v, want shared", it.kind, it.name, ch.group)
		}
		want := slices.DeleteFunc(slices.Clone(fiveAgents), func(tool string) bool { return !supportedBy(t, tool, it.kind) })
		if !slices.Equal(ch.reach, want) {
			t.Errorf("%s %q reaches %v, want %v", it.kind, it.name, ch.reach, want)
		}
	}
	c.apply()
	if reviews := findChoice(t, c, library.KindRule, "Reviews"); len(reviews.cand.it.Targets.Include) != 0 {
		t.Errorf("shared rule targets %v, want every agent", reviews.cand.it.Targets.Include)
	}
	denies := permissionChoices(c, func(p *library.PortablePermission) bool {
		return slices.Contains(p.DenyPaths, "~/Library/Keychains/**")
	})
	if len(denies) != 1 {
		t.Fatalf("the Keychain deny is in %d choices, want one", len(denies))
	}
	want := slices.DeleteFunc(slices.Clone(fiveAgents), func(tool string) bool { return !supportedBy(t, tool, library.KindPermission) })
	if slices.Contains(denies[0].reach, adapter.Codex) || !slices.Equal(denies[0].unsupported, []string{adapter.Codex}) {
		t.Errorf("Keychain deny reach %v unsupported %v, want codex, which cannot write path denies, unsupported", denies[0].reach, denies[0].unsupported)
	}
	if denies[0].group != GroupShared || !slices.Equal(denies[0].cand.it.Targets.Include, want) {
		t.Errorf("Keychain deny group %v targets %v, want shared with %v", denies[0].group, denies[0].cand.it.Targets.Include, want)
	}
	if !c.guards || !c.registerMCP {
		t.Errorf("guards %v, register MCP %v, want both on", c.guards, c.registerMCP)
	}
}

func supportedBy(t *testing.T, tool string, kind library.Kind) bool {
	t.Helper()
	for _, a := range adapter.All() {
		if a.ID() == tool {
			return a.Capabilities().Kinds[kind]
		}
	}
	t.Fatalf("no adapter %s", tool)
	return false
}

func TestDecideKeepsMCPServersHooksAndAllowsWithTheirAgent(t *testing.T) {
	env := fiveAgentHome(t)
	allowlist := library.Item{
		Kind:     library.KindPermission,
		Name:     "Gemini permissions",
		Portable: &library.PortablePermission{DenyCommands: []string{"rm -rf"}, AllowMCPServers: []string{"docs"}},
	}

	c, _ := decideAfter(t, env, &onlyPrimary{}, adapter.ClaudeCode, func(s *firstRunState) {
		imported := s.scopes[0].byTool[adapter.GeminiCLI]
		imported.Items = append(imported.Items, allowlist)
		s.scopes[0].byTool[adapter.GeminiCLI] = imported
	})
	c.apply()

	tracker := findChoice(t, c, library.KindMCP, "tracker")
	if tracker.group != GroupKept || !slices.Equal(tracker.reach, []string{adapter.Codex}) {
		t.Errorf("tracker group %v reach %v, want kept with codex", tracker.group, tracker.reach)
	}
	hook := findChoice(t, c, library.KindHook, "PreToolUse Bash")
	if hook.group != GroupKept || !slices.Equal(hook.cand.it.Targets.Include, []string{adapter.ClaudeCode}) {
		t.Errorf("hook group %v targets %v, want kept with claude-code", hook.group, hook.cand.it.Targets.Include)
	}
	for _, ch := range c.items {
		if ch.cand.it.Kind == library.KindMCP && ch.group != GroupKept {
			t.Errorf("MCP server %q group %v, want kept", ch.cand.it.Name, ch.group)
		}
	}
	allows := permissionChoices(c, func(p *library.PortablePermission) bool { return len(p.AllowMCPServers) > 0 })
	if len(allows) == 0 {
		t.Fatal("no choice holds the MCP allowlist")
	}
	for _, ch := range allows {
		p := ch.cand.it.Portable
		if len(p.DenyCommands) > 0 || len(p.DenyPaths) > 0 {
			t.Errorf("the MCP allowlist shares an item with denies: %+v", p)
		}
		if ch.group != GroupKept || !slices.Equal(ch.cand.it.Targets.Include, []string{adapter.GeminiCLI}) {
			t.Errorf("allowlist group %v targets %v, want kept with gemini-cli", ch.group, ch.cand.it.Targets.Include)
		}
	}
	rm := permissionChoices(c, func(p *library.PortablePermission) bool { return slices.Contains(p.DenyCommands, "rm -rf") })
	if len(rm) != 1 || rm[0].group != GroupShared || len(rm[0].cand.it.Portable.AllowMCPServers) != 0 {
		t.Errorf("the deny beside the allowlist is not split out and shared: %d choices", len(rm))
	}
	security := permissionChoices(c, func(p *library.PortablePermission) bool {
		return slices.ContainsFunc(p.DenyCommands, func(cmd string) bool { return strings.Contains(cmd, "security") })
	})
	if len(security) != 1 || security[0].group != GroupShared {
		t.Errorf("the security deny is not shared: %d choices", len(security))
	}
	for _, ch := range c.items {
		if ch.cand.it.Kind == library.KindPermission && ch.cand.it.Portable == nil && ch.group != GroupKept {
			t.Errorf("native permission %q group %v, want kept", ch.cand.it.Name, ch.group)
		}
	}
}

func TestDecidePrimaryVersionWins(t *testing.T) {
	env := fiveAgentHome(t)
	appendFile(t, filepath.Join(env.Home, ".claude", "CLAUDE.md"), "\n## Testing\n\nRun the unit tests before pushing.\n")
	appendFile(t, filepath.Join(env.Home, ".codex", "AGENTS.md"), "\n## Testing\n\nRun every test before pushing.\n")

	c, _ := decideIn(t, env, &onlyPrimary{}, adapter.Codex)

	rule := findChoice(t, c, library.KindRule, "Testing")
	if rule.group != GroupDifferent || rule.winner != adapter.Codex {
		t.Fatalf("Testing group %v winner %q, want different with codex winning", rule.group, rule.winner)
	}
	if !strings.Contains(rule.cand.it.Body, "Run every test") {
		t.Errorf("chosen Testing body %q is not the codex version", rule.cand.it.Body)
	}
	for _, tool := range []string{adapter.ClaudeCode, adapter.Codex} {
		if _, found := rule.versions[tool]; !found {
			t.Errorf("versions lack %s: %v", tool, rule.versions)
		}
	}
	if !strings.Contains(rule.versions[adapter.ClaudeCode].Body, "Run the unit tests") {
		t.Errorf("claude-code version %q", rule.versions[adapter.ClaudeCode].Body)
	}
	if commits := findChoice(t, c, library.KindRule, "Commits"); commits.group != GroupShared {
		t.Errorf("identical Commits group %v, want shared", commits.group)
	}
}

func TestDecideWithoutPrimaryCopyTheBiggestAgentWins(t *testing.T) {
	env := fiveAgentHome(t)
	var extra strings.Builder
	for _, name := range []string{"One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven", "Twelve"} {
		fmt.Fprintf(&extra, "\n## Codex %s\n\nCodex rule %s.\n", name, name)
	}
	appendFile(t, filepath.Join(env.Home, ".codex", "AGENTS.md"), extra.String()+"\n## Deploy\n\nDeploy from the release branch.\n")
	appendFile(t, filepath.Join(env.Home, ".claude", "CLAUDE.md"), "\n## Deploy\n\nDeploy from main.\n")

	c, _ := decideIn(t, env, &onlyPrimary{}, adapter.GeminiCLI)

	deploy := findChoice(t, c, library.KindRule, "Deploy")
	if deploy.group != GroupDifferent || deploy.winner != adapter.Codex {
		t.Fatalf("Deploy group %v winner %q, want different with codex (the agent with the most items) winning", deploy.group, deploy.winner)
	}
	if !strings.Contains(deploy.cand.it.Body, "release branch") {
		t.Errorf("chosen Deploy body %q is not the codex version", deploy.cand.it.Body)
	}
}

func TestDecideAsksNothing(t *testing.T) {
	env := fiveAgentHome(t)
	appendFile(t, filepath.Join(env.Home, ".codex", "AGENTS.md"), "\n## Codex only\n\nOnly Codex has this rule.\n")
	addFile(t, filepath.Join(env.Home, ".claude", "rules", "Go Style.md"), "## Go Style\n\nRun gofmt before committing.\n")
	p := &onlyPrimary{}

	c, s := decideIn(t, env, p, "")

	if len(p.asked) > 0 {
		t.Fatalf("decide asked %q", p.asked)
	}
	if s.primary == "" || c.primary != s.primary {
		t.Errorf("primary %q, choices primary %q", s.primary, c.primary)
	}
	if ch := findChoice(t, c, library.KindRule, "Codex only"); ch.group != GroupShared {
		t.Errorf("single agent rule group %v, want shared", ch.group)
	}
	style := findChoice(t, c, library.KindRule, "Go Style")
	if style.group != GroupShared || !slices.Contains(style.reach, adapter.Codex) || !slices.Equal(style.cand.it.Targets.Exclude, []string{adapter.ClaudeCode}) {
		t.Errorf("Go Style group %v reach %v excludes %v, want shared while claude-code keeps loading its own file", style.group, style.reach, style.cand.it.Targets.Exclude)
	}
}

func TestDecideCountsSymlinkedFilesAsLeftAlone(t *testing.T) {
	env := fiveAgentHome(t)
	dotfiles := filepath.Join(env.Home, "dotfiles", "AGENTS.md")
	codex := filepath.Join(env.Home, ".codex", "AGENTS.md")
	data, err := os.ReadFile(codex)
	if err != nil {
		t.Fatal(err)
	}
	addFile(t, dotfiles, string(data))
	if err := os.Remove(codex); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfiles, codex); err != nil {
		t.Fatal(err)
	}

	c, _ := decideIn(t, env, &onlyPrimary{}, adapter.ClaudeCode)

	if c.leftAlone != 1 {
		t.Errorf("left alone %d, want the one symlinked AGENTS.md", c.leftAlone)
	}
}

func TestDecideLeavesOutAgentsThatCannotExpressAnItem(t *testing.T) {
	env := fiveAgentHome(t)
	addFile(t, filepath.Join(env.Home, ".claude", "rules", "go-style.md"), "---\npaths:\n  - \"**/*.go\"\n---\n## Go Style\n\nRun gofmt before committing.\n")

	c, _ := decideIn(t, env, &onlyPrimary{}, adapter.ClaudeCode)

	style := findChoice(t, c, library.KindRule, "Go Style")
	if slices.Contains(style.reach, adapter.Codex) || !slices.Contains(style.unsupported, adapter.Codex) {
		t.Errorf("Go Style reach %v unsupported %v, want codex unsupported, not reached", style.reach, style.unsupported)
	}
	if !slices.Contains(style.reach, adapter.ClaudeCode) {
		t.Errorf("Go Style reach %v lacks claude-code, which holds it", style.reach)
	}
	if commits := findChoice(t, c, library.KindRule, "Commits"); len(commits.unsupported) != 0 || len(commits.reach) != len(fiveAgents) {
		t.Errorf("Commits reach %v unsupported %v, want every agent", commits.reach, commits.unsupported)
	}
}
