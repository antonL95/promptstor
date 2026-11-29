package doctor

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

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/backup"
	"github.com/antonL95/promptstor/internal/config"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/policy"
	"github.com/antonL95/promptstor/internal/testenv"
)

type summaryPrompter struct {
	replies   []string
	ticks     map[string][]string
	picks     map[string]string
	asked     []string
	summaries []string
	lists     map[string][]string
	rows      []PickRow
}

func (p *summaryPrompter) Select(q string, opts []string, def int) (int, error) {
	p.asked = append(p.asked, q)
	if q == questionPrimary {
		return def, nil
	}
	if !strings.HasPrefix(q, summaryTitle) {
		return 0, fmt.Errorf("%w: %s", errAsked, q)
	}
	p.summaries = append(p.summaries, q)
	reply := "Apply"
	if len(p.replies) > 0 {
		reply, p.replies = p.replies[0], p.replies[1:]
	}
	at := slices.IndexFunc(opts, func(opt string) bool { return strings.HasPrefix(opt, reply) })
	if at < 0 {
		return 0, fmt.Errorf("summary has no option %q in %v", reply, opts)
	}
	return at, nil
}

func (p *summaryPrompter) MultiSelect(q string, opts []string, defs []int) ([]int, error) {
	list, _, _ := strings.Cut(q, ":")
	p.asked = append(p.asked, list)
	if p.lists == nil {
		p.lists = map[string][]string{}
	}
	p.lists[list] = opts
	want, found := p.ticks[list]
	if !found {
		return defs, nil
	}
	var picked []int
	for at, opt := range opts {
		if slices.ContainsFunc(want, func(name string) bool { return strings.HasPrefix(opt, name+" ") || opt == name }) {
			picked = append(picked, at)
		}
	}
	return picked, nil
}

func (p *summaryPrompter) Confirm(q string, _ bool) (bool, error) {
	p.asked = append(p.asked, q)
	return false, fmt.Errorf("%w: %s", errAsked, q)
}

func (p *summaryPrompter) Pick(q string, rows []PickRow) ([]int, error) {
	p.asked = append(p.asked, q)
	p.rows = rows
	chosen := make([]int, len(rows))
	for i, row := range rows {
		chosen[i] = row.Chosen
		if want, found := p.picks[row.Label]; found {
			chosen[i] = slices.Index(row.Options, want)
		}
	}
	return chosen, nil
}

func summaryDoctor(env paths.Env, p Prompter, opt Options) *doctor {
	return &doctor{e: replaceEngine(env), p: p, w: &writer{w: io.Discard}, opt: opt}
}

func settled(t *testing.T, env paths.Env, p Prompter, primary string) (*doctor, *firstRunState) {
	t.Helper()
	d := summaryDoctor(env, p, Options{Primary: primary})
	s := &firstRunState{found: d.detect()}
	if err := d.discover(s); err != nil {
		t.Fatal(err)
	}
	if err := d.settle(s); err != nil {
		t.Fatal(err)
	}
	return d, s
}

func summaryHome(t *testing.T) paths.Env {
	t.Helper()
	env := fiveAgentHome(t)
	appendFile(t, filepath.Join(env.Home, ".claude", "CLAUDE.md"), "\n## Reviews\n\nAsk for a second reviewer on large changes.\n\n## Testing\n\nRun the unit tests before pushing.\n")
	appendFile(t, filepath.Join(env.Home, ".codex", "AGENTS.md"), "\n## Testing\n\nRun every test before pushing.\n")
	addFile(t, filepath.Join(env.Home, ".codex", "skills", "lint-check", "SKILL.md"), "---\nname: lint-check\ndescription: Run the linters.\n---\nRun every linter the project configures.\n")
	return env
}

func TestSummaryGolden(t *testing.T) {
	env := summaryHome(t)

	_, s := settled(t, env, &summaryPrompter{}, adapter.Codex)

	testenv.Golden(t, filepath.Join("testdata", "golden", "summary.txt"), []byte(renderSummary(s.choices)))
}

func TestSummaryOptions(t *testing.T) {
	for _, tc := range []struct {
		name string
		home func(t *testing.T) paths.Env
		want []string
	}{
		{"with differences", summaryHome, []string{"Apply", "Change what is shared", "Review the 1 difference", "Cancel"}},
		{"without differences", fiveAgentHome, []string{"Apply", "Change what is shared", "Cancel"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, s := settled(t, tc.home(t), &summaryPrompter{}, adapter.Codex)
			if got := summaryOptions(s.choices); !slices.Equal(got, tc.want) {
				t.Errorf("options %q, want %q", got, tc.want)
			}
		})
	}
}

func TestChangeStartsWithAgentsThenOneListPerKind(t *testing.T) {
	env := summaryHome(t)
	p := &summaryPrompter{
		replies: []string{"Change what is shared", "Apply"},
		ticks: map[string][]string{
			"Rules":       {"Commits", "Testing"},
			"MCP servers": {"tracker"},
		},
	}
	d, s := settled(t, env, p, adapter.Codex)

	apply, err := d.summaryLoop(s)
	if err != nil || !apply {
		t.Fatalf("summary loop = %v, %v", apply, err)
	}

	var lists []string
	for _, q := range p.asked {
		if q != questionPrimary && !strings.HasPrefix(q, summaryTitle) {
			lists = append(lists, q)
		}
	}
	if want := []string{"Agents", "Rules", "Skills", "Commands", "Denies", "MCP servers", "Hooks"}; !slices.Equal(lists, want) {
		t.Fatalf("lists %q, want %q", lists, want)
	}
	if !slices.Equal(s.selected, fiveAgents) {
		t.Errorf("selected %v after an unchanged agents list", s.selected)
	}
	reviews := findChoice(t, s.choices, library.KindRule, "Reviews")
	if reviews.group != GroupKept || !slices.Equal(reviews.reach, []string{adapter.ClaudeCode}) || !slices.Equal(reviews.cand.it.Targets.Include, []string{adapter.ClaudeCode}) {
		t.Errorf("unticked Reviews group %v reach %v targets %v, want kept with claude-code", reviews.group, reviews.reach, reviews.cand.it.Targets.Include)
	}
	tracker := findChoice(t, s.choices, library.KindMCP, "tracker")
	if tracker.group != GroupShared || len(tracker.cand.it.Targets.Include) != 0 || len(tracker.reach) < 2 {
		t.Errorf("ticked tracker group %v reach %v targets %v, want shared with every agent", tracker.group, tracker.reach, tracker.cand.it.Targets.Include)
	}
	if len(p.summaries) != 2 || p.summaries[0] == p.summaries[1] {
		t.Fatalf("the summary was not redrawn with new counts:\n%s", strings.Join(p.summaries, "\n----\n"))
	}
	if !strings.Contains(p.summaries[1], "Keep with their agent      1 rule, ") {
		t.Errorf("redrawn summary:\n%s", p.summaries[1])
	}
	if !slices.ContainsFunc(p.lists["Rules"], func(opt string) bool { return strings.HasPrefix(opt, "Reviews") && strings.Contains(opt, "all agents") }) {
		t.Errorf("rules list %q does not say where Reviews goes", p.lists["Rules"])
	}
}

func TestChangeUntickingAnAgentLeavesItOut(t *testing.T) {
	env := summaryHome(t)
	p := &summaryPrompter{
		replies: []string{"Change what is shared", "Apply"},
		ticks:   map[string][]string{"Agents": {"Codex", "Claude Code"}},
	}
	d, s := settled(t, env, p, adapter.Codex)

	if _, err := d.summaryLoop(s); err != nil {
		t.Fatal(err)
	}

	if want := []string{adapter.ClaudeCode, adapter.Codex}; !slices.Equal(s.selected, want) || !slices.Equal(s.choices.tools, want) {
		t.Errorf("selected %v, choices tools %v, want %v", s.selected, s.choices.tools, want)
	}
	if commits := findChoice(t, s.choices, library.KindRule, "Commits"); slices.Contains(commits.reach, adapter.GeminiCLI) {
		t.Errorf("Commits still reaches gemini-cli: %v", commits.reach)
	}
}

func TestChangeNeverDropsThePrimary(t *testing.T) {
	env := summaryHome(t)
	p := &summaryPrompter{
		replies: []string{"Change what is shared", "Apply"},
		ticks:   map[string][]string{"Agents": {"Claude Code"}},
	}
	d, s := settled(t, env, p, adapter.Codex)

	if _, err := d.summaryLoop(s); err != nil {
		t.Fatal(err)
	}

	if !slices.Contains(s.selected, adapter.Codex) {
		t.Errorf("selected %v lost the primary", s.selected)
	}
}

func TestReviewSwitchesTheWinner(t *testing.T) {
	env := differingSkillHome(t)
	p := &summaryPrompter{replies: []string{"Review", "Apply"}, picks: map[string]string{"testing": "Claude Code"}}
	var out strings.Builder

	if _, err := Run(replaceEngine(env), p, &out, Options{Primary: adapter.Codex}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}

	if len(p.rows) != 1 || p.rows[0].Label != "testing" || p.rows[0].Options[p.rows[0].Chosen] != "Codex" {
		t.Fatalf("review rows %+v, want testing with codex chosen", p.rows)
	}
	if !strings.Contains(p.summaries[1], "Claude Code's version replaces the others") {
		t.Errorf("summary after review:\n%s", p.summaries[1])
	}
	cfg, found, err := config.Load(env.ConfigFile())
	if err != nil || !found {
		t.Fatalf("config not saved: %v", err)
	}
	for _, name := range []string{"SKILL.md", "checklist.md"} {
		if !slices.Contains(cfg.Adopted, sharedSkill(env, name)) {
			t.Errorf("adopted %v lacks the losing codex copy %s", cfg.Adopted, name)
		}
		if got, want := contentOf(t, sharedSkill(env, name)), contentOf(t, claudeSkill(env, name)); got != want {
			t.Errorf("codex %s does not follow the claude version:\n%s", name, got)
		}
	}
	snap := firstRunSnapshot(t, env)
	for _, name := range []string{"SKILL.md", "checklist.md"} {
		if !slices.ContainsFunc(snap.Files, func(f backup.SnapFile) bool { return f.Path == sharedSkill(env, name) }) {
			t.Errorf("snapshot lacks the replaced %s", sharedSkill(env, name))
		}
	}
	if _, err := replaceEngine(env).Backups().Restore(cfg.FirstRunSnapshot, "", false); err != nil {
		t.Fatal(err)
	}
	if got := contentOf(t, sharedSkill(env, "SKILL.md")); got != codexVersion {
		t.Errorf("restored codex SKILL.md:\n%q", got)
	}
}

func firstRunSnapshot(t *testing.T, env paths.Env) backup.Snapshot {
	t.Helper()
	snaps, err := backup.Store{Env: env}.List()
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(snaps, func(s backup.Snapshot) bool { return s.Reason == backup.ReasonFirstRun })
	if at < 0 {
		t.Fatalf("no first-run snapshot in %v", snaps)
	}
	return snaps[at]
}

func TestReviewDiffShowsTheLosingFileBytes(t *testing.T) {
	env := fiveAgentHome(t)
	addFile(t, claudeSkill(env, "SKILL.md"), codexVersion)
	addFile(t, sharedSkill(env, "SKILL.md"), "---\nname: testing\ndescription: Run every test.\nallowed-tools: Read\n---\nRun every test.\n")
	p := &summaryPrompter{replies: []string{"Review", "Cancel"}}
	d, s := settled(t, env, p, adapter.ClaudeCode)

	if _, err := d.summaryLoop(s); err != nil {
		t.Fatal(err)
	}

	if len(p.rows) != 1 {
		t.Fatalf("rows %+v", p.rows)
	}
	row := p.rows[0]
	detail := row.Details[row.Chosen]
	if !strings.Contains(detail, "-allowed-tools: Read") {
		t.Errorf("detail for %s:\n%s", row.Options[row.Chosen], detail)
	}
	if lines := strings.Count(detail, "\n"); lines > reviewDiffLines+1 {
		t.Errorf("detail has %d lines, want at most %d", lines, reviewDiffLines+1)
	}
}

func TestCancelWritesNothing(t *testing.T) {
	for name, p := range map[string]func() Prompter{
		"cancel": func() Prompter { return &summaryPrompter{replies: []string{"Cancel"}} },
		"ctrl c at the summary": func() Prompter {
			return TermPrompter(&chunks{parts: []string{keyEnterTyped, "\x03"}}, io.Discard, &flushTerminal{})
		},
		"cancel after change": func() Prompter { return &summaryPrompter{replies: []string{"Change what is shared", "Cancel"}} },
		"cancel after review": func() Prompter { return &summaryPrompter{replies: []string{"Review", "Cancel"}} },
		"ctrl c in a change list": func() Prompter {
			return TermPrompter(&chunks{parts: []string{keyEnterTyped, "\x1b[B" + keyEnterTyped, "\x03"}}, io.Discard, &flushTerminal{})
		},
		"ctrl c in review": func() Prompter {
			return TermPrompter(&chunks{parts: []string{keyEnterTyped, "\x1b[B\x1b[B" + keyEnterTyped, "\x03"}}, io.Discard, &flushTerminal{})
		},
		"ctrl c after a rebuild": func() Prompter {
			return TermPrompter(&chunks{parts: []string{keyEnterTyped, "\x1b[B\x1b[B" + keyEnterTyped, "\x1b[C" + keyEnterTyped, "\x03"}}, io.Discard, &flushTerminal{})
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := summaryHome(t)
			before := testenv.TreeHash(t, env.Home)
			var out strings.Builder

			_, err := Run(replaceEngine(env), p(), &out, Options{})

			if !errors.Is(err, ErrCancelled) {
				t.Fatalf("error %v, want cancelled\n%s", err, out.String())
			}
			if testenv.TreeHash(t, env.Home) != before {
				t.Error("a cancelled first run wrote to the home")
			}
			for _, path := range []string{env.ConfigFile(), env.LibraryDir(), env.AcksPath(), env.BackupDir()} {
				if _, err := os.Lstat(path); err == nil {
					t.Errorf("%s exists after cancel", path)
				}
			}
		})
	}
}

const keyEnterTyped = "\r"

type chunks struct{ parts []string }

func (c *chunks) Read(b []byte) (int, error) {
	if len(c.parts) == 0 {
		return 0, io.EOF
	}
	n := copy(b, c.parts[0])
	c.parts = c.parts[1:]
	return n, nil
}

type flushTerminal struct{ discards int }

func (t *flushTerminal) MakeRaw() (func() error, error) { return func() error { return nil }, nil }

func (t *flushTerminal) Size() (int, int, error) { return 100, 40, nil }

func (t *flushTerminal) DiscardInput() error {
	t.discards++
	return nil
}

func TestStrayEnterTypedDuringImportDoesNotApply(t *testing.T) {
	env := fiveAgentHome(t)
	before := testenv.TreeHash(t, env.Home)
	term := &flushTerminal{}
	down := "\x1b[B"
	in := &chunks{parts: []string{keyEnterTyped + keyEnterTyped + keyEnterTyped, down + down + keyEnterTyped}}
	var out bytes.Buffer

	_, err := Run(replaceEngine(env), TermPrompter(in, &out, term), &out, Options{})

	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("error %v, want the summary to wait and then cancel\n%s", err, out.String())
	}
	if term.discards == 0 {
		t.Error("the terminal input queue was not flushed before the summary")
	}
	if testenv.TreeHash(t, env.Home) != before {
		t.Error("a typed ahead Enter applied the first run")
	}
}

func singleAgentHome(t *testing.T) paths.Env {
	t.Helper()
	env := fiveAgentHome(t)
	for _, path := range []string{".claude", ".claude.json", ".gemini", filepath.Join(".config", "opencode")} {
		if err := os.RemoveAll(filepath.Join(env.Home, path)); err != nil {
			t.Fatal(err)
		}
	}
	return env
}

func TestSingleAgentSummary(t *testing.T) {
	env := singleAgentHome(t)
	p := &summaryPrompter{}
	var out strings.Builder

	if _, err := Run(replaceEngine(env), p, &out, Options{}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}

	if slices.Contains(p.asked, questionPrimary) {
		t.Error("the primary question was asked with one agent")
	}
	if len(p.summaries) != 1 || !strings.Contains(p.summaries[0], "Only Codex was found, so nothing is shared yet.") || strings.Contains(p.summaries[0], groupLabels[GroupShared]) {
		t.Errorf("summary:\n%s", strings.Join(p.summaries, "\n"))
	}
	cfg, found, err := config.Load(env.ConfigFile())
	if err != nil || !found || cfg.Primary != adapter.Codex {
		t.Fatalf("config %+v found %v: %v", cfg, found, err)
	}
	items, err := library.LoadLayer(env.LibraryDir(), library.LayerPersonal, library.LoadOptions{})
	if err != nil || !slices.ContainsFunc(items, func(it library.Item) bool { return it.Name == "Commits" }) {
		t.Errorf("library %v: %v", items, err)
	}
	if got := contentOf(t, filepath.Join(env.Home, ".codex", "AGENTS.md")); strings.Count(got, "Write conventional commit subjects.") != 1 {
		t.Errorf("codex AGENTS.md after apply:\n%s", got)
	}
}

func partlyDenyHome(t *testing.T) paths.Env {
	t.Helper()
	env := fiveAgentHome(t)
	addFile(t, filepath.Join(env.Home, ".claude", "settings.json"), `{
  "permissions": {
    "deny": [
      "Bash(rm:*)",
      "Read(~/.ssh/**)",
      "Edit(~/.ssh/**)",
      "Read(~/Library/Keychains/**)",
      "Edit(~/Library/Keychains/**)"
    ]
  }
}
`)
	return env
}

func TestSummaryNamesAgentsThatCannotTakeAnItem(t *testing.T) {
	env := partlyDenyHome(t)

	_, s := settled(t, env, &summaryPrompter{}, adapter.ClaudeCode)
	summary := renderSummary(s.choices)

	for _, want := range []string{"Codex: cannot enforce 1 deny, enforces 1 deny only partly."} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary lacks %q:\n%s", want, summary)
		}
	}
	for _, ch := range s.choices.items {
		if slices.Contains(ch.unsupported, adapter.Codex) && slices.Contains(ch.reach, adapter.Codex) {
			t.Errorf("%q counts codex as reached and unsupported", ch.cand.it.Name)
		}
	}
}

func TestSummaryShowsKeptCopies(t *testing.T) {
	env := fiveAgentHome(t)
	addFile(t, filepath.Join(env.Home, ".claude", "rules", "testing.md"), "## Testing\n\nRun the unit tests.\n")
	addFile(t, filepath.Join(env.Home, ".codex", "AGENTS.md"), "## Testing\n\nRun every test.\n")

	_, s := settled(t, env, &summaryPrompter{}, adapter.Codex)
	summary := renderSummary(s.choices)

	if !strings.Contains(summary, "Claude Code: keeps its own Testing.") {
		t.Errorf("summary hides the kept copy:\n%s", summary)
	}
	if strings.Contains(summary, "replaced") {
		t.Errorf("a kept copy is counted as replaced:\n%s", summary)
	}
}

func TestSummaryCountsReplacedFilesAndMovedRules(t *testing.T) {
	t.Run("different copies", func(t *testing.T) {
		env := differingSkillHome(t)

		_, s := settled(t, env, &summaryPrompter{}, adapter.Codex)

		if summary := renderSummary(s.choices); !strings.Contains(summary, "2 files replaced, 2 rules moved into the managed section.") {
			t.Errorf("summary:\n%s", summary)
		}
	})
	t.Run("formatting only copies", func(t *testing.T) {
		env := fiveAgentHome(t)
		addFile(t, claudeSkill(env, "SKILL.md"), codexVersion)
		addFile(t, sharedSkill(env, "SKILL.md"), "---\ndescription: \"Run every test.\"\nname: testing\n---\nRun every test.\n")

		_, s := settled(t, env, &summaryPrompter{}, adapter.ClaudeCode)

		if summary := renderSummary(s.choices); strings.Contains(summary, "replaced") {
			t.Errorf("an adoption that only changes formatting is mentioned:\n%s", summary)
		}
	})
}

func TestFirstRunAcknowledgesTheDeniesItShares(t *testing.T) {
	env := partlyDenyHome(t)
	p := &summaryPrompter{}
	var out strings.Builder

	if _, err := Run(replaceEngine(env), p, &out, Options{Primary: adapter.ClaudeCode}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}

	cfg, _, err := config.Load(env.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	acks, err := policy.LoadAcks(env.AcksPath())
	if err != nil {
		t.Fatal(err)
	}
	e := replaceEngine(env)
	e.Config, e.Acks = cfg, acks
	r, err := drift.Check(e, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Findings {
		if f.Kind == drift.KindAckRequired {
			t.Errorf("acknowledgement still needed after the first run: %+v", f)
		}
	}
	if !slices.ContainsFunc(acks.List, func(a policy.Ack) bool { return a.Tool == adapter.Codex }) {
		t.Errorf("acks %+v lack the codex acknowledgement the summary named", acks.List)
	}
}

func TestFirstRunRecordsNoAckTheSummaryDidNotName(t *testing.T) {
	env := fiveAgentHome(t)
	addFile(t, filepath.Join(env.Home, ".claude", "settings.json"), "{\n  \"permissions\": {\n    \"deny\": [\"Bash(rm:*)\"]\n  }\n}\n")
	for _, path := range []string{filepath.Join(".config", "opencode"), filepath.Join(".gemini", "antigravity-cli")} {
		if err := os.RemoveAll(filepath.Join(env.Home, path)); err != nil {
			t.Fatal(err)
		}
	}
	p := &summaryPrompter{}
	var out strings.Builder

	if _, err := Run(replaceEngine(env), p, &out, Options{Primary: adapter.ClaudeCode}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}

	acks, err := policy.LoadAcks(env.AcksPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range acks.List {
		if a.Tool != adapter.ClaudeCode && !strings.Contains(p.summaries[0], agentName(a.Tool)) {
			t.Errorf("ack for %s without a summary line naming it:\n%s", a.Tool, p.summaries[0])
		}
	}
}

func TestLeftAloneCountsItems(t *testing.T) {
	env := fiveAgentHome(t)
	appendFile(t, filepath.Join(env.Home, ".codex", "AGENTS.md"), "\n## Testing\n\nRun every test.\n")
	linkInto(t, env, filepath.Join(env.Home, ".codex", "AGENTS.md"))

	_, s := settled(t, env, &summaryPrompter{}, adapter.ClaudeCode)

	if s.choices.leftAlone != 2 {
		t.Errorf("left alone %d, want the two rules in the symlinked AGENTS.md", s.choices.leftAlone)
	}
	if summary := renderSummary(s.choices); !strings.Contains(summary, "Left alone                 2 items in files managed elsewhere (symlinks)") {
		t.Errorf("summary:\n%s", summary)
	}
}
