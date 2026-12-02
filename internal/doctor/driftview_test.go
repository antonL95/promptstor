package doctor

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
	"github.com/antonL95/promptstor/internal/testenv"
)

const (
	driftHomeDir = "/fixture/home"
	driftRule    = library.ID("ps_0000000000000000000000DV01")
	driftDeny    = library.ID("ps_0000000000000000000000DV02")
	driftServer  = library.ID("ps_0000000000000000000000DV03")
)

func driftItems() map[library.ID]library.Item {
	return map[library.ID]library.Item{
		driftRule:   {ID: driftRule, Kind: library.KindRule, Name: "commit-style"},
		driftDeny:   {ID: driftDeny, Kind: library.KindPermission, Name: "no-curl-pipe", Portable: &library.PortablePermission{DenyCommands: []string{"curl"}}},
		driftServer: {ID: driftServer, Kind: library.KindMCP, Name: "search"},
	}
}

func driftFixture(changes ...plan.FileChange) driftSource {
	return driftSource{
		home:    driftHomeDir,
		agents:  5,
		library: "0de2a87f00112233",
		items:   driftItems(),
		changes: changes,
	}
}

func viewOf(source driftSource, findings ...drift.Finding) DriftView {
	return driftView(drift.Report{Findings: findings}, source)
}

func inHome(parts ...string) string {
	return filepath.Join(append([]string{driftHomeDir}, parts...)...)
}

func adoptedReason() string {
	return adapter.ProvidedBy(inHome("shared.md")) + fmt.Sprintf(adapter.ReasonAdoptedCopy, inHome("mine.md"))
}

func TestDriftViewGroupsEveryKind(t *testing.T) {
	none := KnownMark(-1)
	cases := []struct {
		name    string
		finding drift.Finding
		group   DriftGroup
		mark    KnownMark
	}{
		{"hand edit", drift.Finding{Kind: drift.KindHandEdit, Tool: adapter.ClaudeCode, Item: driftRule}, DriftDecide, none},
		{"ack required", drift.Finding{Kind: drift.KindAckRequired, Tool: adapter.Codex, Item: driftDeny, Name: "no-curl-pipe"}, DriftDecide, none},
		{"runtime grant", drift.Finding{Kind: drift.KindRuntimeGrant, Tool: adapter.ClaudeCode, Name: "Bash(git status)"}, DriftDecide, none},
		{"shared conflict with a copy", drift.Finding{Kind: drift.KindSharedConflict, Tool: adapter.OpenCode, Name: "search", Copy: inHome("copy.md")}, DriftDecide, none},
		{"adopted copy", drift.Finding{Kind: drift.KindInfo, Tool: adapter.OpenCode, Name: "search", Copy: inHome("mine.md"), Detail: adoptedReason()}, DriftDecide, none},
		{"pending", drift.Finding{Kind: drift.KindPending, Tool: adapter.Codex, Path: inHome("AGENTS.md")}, DriftSync, none},
		{"missing", drift.Finding{Kind: drift.KindMissing, Tool: adapter.Codex, Path: inHome("AGENTS.md")}, DriftSync, none},
		{"unenforced deny", drift.Finding{Kind: drift.KindUnenforcedDeny, Tool: adapter.GeminiCLI, Item: driftDeny, Path: inHome("deny.toml"), Detail: "symlinked -> x"}, DriftFixByHand, none},
		{"left behind", drift.Finding{Kind: drift.KindLeftBehind, Tool: adapter.GeminiCLI, Path: inHome("GEMINI.md"), Detail: "remove it there by hand"}, DriftFixByHand, none},
		{"shared conflict without a copy", drift.Finding{Kind: drift.KindSharedConflict, Tool: adapter.OpenCode, Name: "search", Detail: "conflict"}, DriftFixByHand, none},
		{"unsupported", drift.Finding{Kind: drift.KindUnsupported, Tool: adapter.Codex, Item: driftRule, Name: "commit-style", Detail: "no"}, DriftKnown, KnownCannot},
		{"needs setup", drift.Finding{Kind: drift.KindNeedsSetup, Tool: adapter.Cursor, Item: driftServer, Name: "search", Detail: "needs manual setup: env/API_KEY"}, DriftKnown, KnownCannot},
		{"symlinked", drift.Finding{Kind: drift.KindSymlinked, Tool: adapter.ClaudeCode, Path: inHome("CLAUDE.md"), Detail: "symlinked -> x"}, DriftKnown, KnownElsewhere},
		{"foreign", drift.Finding{Kind: drift.KindForeign, Tool: adapter.ClaudeCode, Name: "boost", Detail: "Boost regenerates it"}, DriftKnown, KnownElsewhere},
		{"external", drift.Finding{Kind: drift.KindExternal, Tool: adapter.OpenCode, Item: driftServer, Detail: "managed externally: x"}, DriftKnown, KnownElsewhere},
		{"ignored file", drift.Finding{Kind: drift.KindIgnoredFile, Tool: adapter.Codex, Path: inHome("a.md"), Detail: "not imported"}, DriftKnown, KnownElsewhere},
		{"unresolved import", drift.Finding{Kind: drift.KindUnresolvedImport, Tool: adapter.Codex, Name: "b.md", Path: inHome("a.md"), Detail: "line 3: missing"}, DriftKnown, KnownNote},
		{"differs", drift.Finding{Kind: drift.KindDiffers, Tool: "codex,cursor", Name: "Style", Detail: "differs from claude-code"}, DriftFixByHand, none},
		{"only in", drift.Finding{Kind: drift.KindOnlyIn, Tool: adapter.Codex, Name: "Style", Detail: "rule not in cursor"}, DriftKnown, KnownNote},
		{"lock violation", drift.Finding{Kind: drift.KindLockViolation, Item: driftRule, Name: "commit-style", Detail: "device layer overrides an item locked"}, DriftKnown, KnownNote},
		{"info note", drift.Finding{Kind: drift.KindInfo, Detail: "loaded twice by cursor, opencode"}, DriftKnown, KnownNote},
		{"stale copy info", drift.Finding{Kind: drift.KindInfo, Tool: adapter.OpenCode, Name: "search", Copy: inHome("copy.md"), Detail: "provided by x"}, DriftKnown, KnownNote},
	}
	var covered []drift.FindingKind
	for _, c := range cases {
		covered = append(covered, c.finding.Kind)
		t.Run(c.name, func(t *testing.T) {
			change := plan.FileChange{Path: c.finding.Path, Op: plan.OpUpdate}
			v := viewOf(driftFixture(change), c.finding)
			if c.mark == none {
				if len(v.Known) != 0 || len(v.Rows) != 1 || v.Rows[0].Group != c.group || v.Rows[0].Text == "" {
					t.Fatalf("rows %+v known %+v, want one row in group %d", v.Rows, v.Known, c.group)
				}
				return
			}
			rows := slices.DeleteFunc(slices.Clone(v.Rows), func(r DriftRow) bool { return r.Group == DriftKnown })
			if len(rows) != 0 || len(v.Known) != 1 || v.Known[0].Mark != c.mark || v.Known[0].Cause == "" {
				t.Fatalf("rows %+v known %+v, want one known line with mark %d", v.Rows, v.Known, c.mark)
			}
		})
	}
	for _, kind := range drift.Kinds() {
		if !slices.Contains(covered, kind) {
			t.Errorf("no case for %s", kind)
		}
	}
}

func TestKnownLinesGroupOneCause(t *testing.T) {
	source := driftFixture()
	source.items = map[library.ID]library.Item{}
	var findings []drift.Finding
	for i := range 19 {
		id := library.ID(fmt.Sprintf("ps_%026d", i))
		source.items[id] = library.Item{ID: id, Kind: library.KindRule, Name: fmt.Sprintf("rule %d", i)}
		findings = append(findings, drift.Finding{Kind: drift.KindUnsupported, Tool: adapter.Antigravity, Item: id, Name: source.items[id].Name, Detail: "Gemini CLI's memory file is a symlink"})
	}
	v := viewOf(source, findings...)
	want := []KnownLine{{Agent: "Antigravity", Mark: KnownCannot, What: "19 rules", Cause: "Gemini CLI's memory file is a symlink"}}
	if !slices.Equal(v.Known, want) {
		t.Fatalf("known %+v, want %+v", v.Known, want)
	}
	if !strings.Contains(renderDrift(v), "can't use 19 rules") {
		t.Errorf("plain report:\n%s", renderDrift(v))
	}
}

func TestDriftViewInSyncOnlyWithKnownLimits(t *testing.T) {
	v := viewOf(driftFixture(),
		drift.Finding{Kind: drift.KindUnsupported, Tool: adapter.Codex, Item: driftRule, Name: "commit-style", Detail: "Codex has no scoped rules"},
		drift.Finding{Kind: drift.KindForeign, Tool: adapter.ClaudeCode, Name: "boost", Detail: "Boost regenerates it"},
	)
	if !v.InSync || v.Lead != "Every agent matches the library." || len(v.Rows) != 0 || len(v.Known) != 2 {
		t.Fatalf("view %+v", v)
	}
	if out := renderDrift(v); !strings.HasPrefix(out, "In sync. Every agent matches the library.\n\nKnown limits (these stay until your setup changes):\n") {
		t.Errorf("plain report:\n%s", out)
	}
}

func TestNoKindThatBlocksCleanIsKnown(t *testing.T) {
	for _, kind := range drift.Kinds() {
		if !kind.BlocksClean() {
			continue
		}
		path := inHome("AGENTS.md")
		v := viewOf(driftFixture(plan.FileChange{Path: path, Op: plan.OpUpdate}), drift.Finding{Kind: kind, Tool: adapter.Codex, Name: "Style", Path: path, Detail: "x"})
		if len(v.Known) != 0 || len(v.Rows) != 1 {
			t.Errorf("%s: rows %+v known %+v, want one row and no known line", kind, v.Rows, v.Known)
		}
	}
}

func TestDriftViewInSyncWithDecisionsSaysSo(t *testing.T) {
	grant := func(name string) drift.Finding {
		return drift.Finding{Kind: drift.KindRuntimeGrant, Tool: adapter.ClaudeCode, Name: name}
	}
	cases := []struct {
		findings []drift.Finding
		want     string
	}{
		{[]drift.Finding{grant("Bash(ls)")}, "In sync, with 1 thing to decide."},
		{[]drift.Finding{grant("Bash(ls)"), grant("Bash(pwd)")}, "In sync, with 2 things to decide."},
	}
	for _, c := range cases {
		v := viewOf(driftFixture(), c.findings...)
		if !v.InSync || v.Lead != c.want {
			t.Errorf("in sync %v lead %q, want %q", v.InSync, v.Lead, c.want)
		}
		if out := renderDrift(v); !strings.HasPrefix(out, c.want+"\n  Decide   ") {
			t.Errorf("plain report:\n%s", out)
		}
	}
}

func ruleItems(source *driftSource, n int) []library.ID {
	var ids []library.ID
	for i := range n {
		id := library.ID(fmt.Sprintf("ps_%026d", i))
		source.items[id] = library.Item{ID: id, Kind: library.KindRule, Name: fmt.Sprintf("rule %d", i)}
		ids = append(ids, id)
	}
	return ids
}

func TestKnownLinesCountEveryItemOfABlockedFile(t *testing.T) {
	path := inHome("AGENTS.md")
	cases := []struct {
		name string
		kind drift.FindingKind
		mark KnownMark
	}{
		{"symlinked", drift.KindSymlinked, KnownElsewhere},
		{"external", drift.KindExternal, KnownElsewhere},
		{"blocked for another reason", drift.KindUnsupported, KnownCannot},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			source := driftFixture()
			ids := ruleItems(&source, 4)
			source.changes = []plan.FileChange{{
				Path:    path,
				Blocked: "blocked",
				Units:   []plan.Unit{{Path: path, Items: ids[:2]}, {Path: path, Items: ids[1:3]}},
				Removed: []manifest.Entry{{Path: path, Items: ids[3:]}},
			}}
			v := viewOf(source, drift.Finding{Kind: c.kind, Tool: adapter.Codex, Item: ids[0], Path: path, Detail: "blocked"})
			if len(v.Known) != 1 || v.Known[0].Mark != c.mark || v.Known[0].What != "4 rules" {
				t.Errorf("known %+v, want 4 rules", v.Known)
			}
		})
	}
	t.Run("a finding about one item", func(t *testing.T) {
		source := driftFixture()
		ids := ruleItems(&source, 3)
		source.changes = []plan.FileChange{{Path: path, Blocked: "blocked", Units: []plan.Unit{{Path: path, Items: ids}}}}
		v := viewOf(source, drift.Finding{Kind: drift.KindUnsupported, Tool: adapter.Codex, Item: ids[0], Name: "rule 0", Detail: "no"})
		if len(v.Known) != 1 || v.Known[0].What != "1 rule" {
			t.Errorf("known %+v, want 1 rule", v.Known)
		}
	})
}

func TestUnenforcedDenyRowNamesEveryDenyOfTheBlockedFile(t *testing.T) {
	const other = library.ID("ps_0000000000000000000000DV04")
	path := inHome("settings.json")
	source := driftFixture(plan.FileChange{Path: path, Blocked: plan.ReasonSymlinked + "x", Units: []plan.Unit{
		{Path: path, Items: []library.ID{driftRule}},
		{Path: path, Items: []library.ID{driftDeny}},
		{Path: path, Items: []library.ID{other}},
	}})
	source.items[other] = library.Item{ID: other, Kind: library.KindPermission, Name: "no-env-files", Portable: &library.PortablePermission{DenyPaths: []string{".env"}}}
	v := viewOf(source, drift.Finding{Kind: drift.KindUnenforcedDeny, Tool: adapter.GeminiCLI, Item: driftRule, Path: path, Detail: "symlinked -> x"})
	want := "Gemini CLI cannot enforce these denies: no-curl-pipe, no-env-files (~/settings.json: symlinked -> x)"
	if len(v.Rows) != 1 || v.Rows[0].Text != want {
		t.Errorf("rows %+v, want %q", v.Rows, want)
	}
}

func TestNotesCarryNoCountWithoutAnItem(t *testing.T) {
	v := viewOf(driftFixture(),
		drift.Finding{Kind: drift.KindForeign, Tool: adapter.ClaudeCode, Name: "boost", Detail: "Boost regenerates it"},
		drift.Finding{Kind: drift.KindInfo, Path: inHome(".agents", "skills"), Detail: "loaded twice by cursor, opencode"},
		drift.Finding{Kind: drift.KindUnsupported, Tool: adapter.Antigravity, Name: "edit guard", Detail: "no edit guard"},
	)
	want := []KnownLine{
		{Agent: "Antigravity", Mark: KnownCannot, What: "1 item", Cause: "no edit guard"},
		{Agent: "Claude Code", Mark: KnownElsewhere, Cause: "Boost regenerates it"},
		{Agent: "Project", Mark: KnownNote, Cause: "~/.agents/skills: loaded twice by Cursor, opencode"},
	}
	if !slices.Equal(v.Known, want) {
		t.Errorf("known %+v\nwant  %+v", v.Known, want)
	}
}

func TestKnownRowCountsTheLimits(t *testing.T) {
	v := viewOf(driftFixture(),
		drift.Finding{Kind: drift.KindRuntimeGrant, Tool: adapter.ClaudeCode, Name: "Bash(ls)"},
		drift.Finding{Kind: drift.KindForeign, Tool: adapter.ClaudeCode, Name: "boost", Detail: "Boost regenerates it"},
	)
	if len(v.Rows) != 2 || v.Rows[1] != (DriftRow{Group: DriftKnown, Text: "1 limit"}) {
		t.Errorf("rows %+v", v.Rows)
	}
}

func TestDriftViewHeader(t *testing.T) {
	source := driftFixture()
	if got, want := viewOf(source).Header, "5 agents · library 0de2a87 · checked just now"; got != want {
		t.Errorf("header %q, want %q", got, want)
	}
	source.agents = 1
	if got, want := viewOf(source).Header, "1 agent · library 0de2a87 · checked just now"; got != want {
		t.Errorf("header %q, want %q", got, want)
	}
}

func TestDriftSourceTakesTheStatusHashAndConfiguredTools(t *testing.T) {
	env := fiveAgentHome(t)
	d := summaryDoctor(env, &summaryPrompter{}, Options{})
	d.e.Config.Tools = []string{adapter.ClaudeCode, adapter.Codex}
	merged, _, err := d.e.Library("")
	if err != nil {
		t.Fatal(err)
	}
	source, err := d.driftSource(policy.KeptCopies{})
	if err != nil {
		t.Fatal(err)
	}
	if source.library != merged.Hash() || source.library == "" || source.agents != 2 || source.home != env.Home {
		t.Errorf("source hash %q agents %d home %q", source.library, source.agents, source.home)
	}
}

func TestDriftSyncRowCountsOnlyFilesThatWillBeWritten(t *testing.T) {
	written := plan.FileChange{Path: inHome("AGENTS.md"), Op: plan.OpUpdate}
	held := plan.FileChange{Path: inHome("CLAUDE.md"), Op: plan.OpNoop, Blocked: plan.ReasonEditedByHand + " (section)"}
	unchanged := plan.FileChange{Path: inHome("GEMINI.md"), Op: plan.OpNoop}
	pending := drift.Finding{Kind: drift.KindPending, Tool: adapter.Codex, Path: written.Path}
	waiting := drift.Finding{Kind: drift.KindPending, Tool: adapter.ClaudeCode, Path: held.Path}

	cases := []struct {
		name     string
		changes  []plan.FileChange
		findings []drift.Finding
		want     []string
	}{
		{"written and held", []plan.FileChange{written, held, unchanged}, []drift.Finding{pending, waiting}, []string{"1 file out of date · Codex · 1 file blocked by an open decision"}},
		{"only held", []plan.FileChange{held}, []drift.Finding{waiting}, []string{"1 file blocked by an open decision"}},
		{"held with only its hand edit reported", []plan.FileChange{written, held}, []drift.Finding{pending, {Kind: drift.KindHandEdit, Tool: adapter.ClaudeCode, Path: held.Path}}, []string{"1 file out of date · Codex · 1 file blocked by an open decision"}},
		{"two agents", []plan.FileChange{written, {Path: inHome("b.md"), Op: plan.OpCreate}}, []drift.Finding{pending, {Kind: drift.KindMissing, Tool: "gemini-cli,codex", Path: inHome("b.md")}}, []string{"2 files out of date · Codex, Gemini CLI"}},
		{"a held file with nothing waiting", []plan.FileChange{held}, nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, row := range viewOf(driftFixture(c.changes...), c.findings...).Rows {
				if row.Group == DriftSync {
					got = append(got, row.Text)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("sync rows %q, want %q", got, c.want)
			}
		})
	}
}

func TestHandEditRowNamesTheFileWhenTheEditedPartHoldsSeveralItems(t *testing.T) {
	path := inHome(".claude", "CLAUDE.md")
	finding := drift.Finding{Kind: drift.KindHandEdit, Tool: adapter.ClaudeCode, Item: driftRule, Path: path}
	both := []library.ID{driftRule, driftServer}
	cases := []struct {
		name   string
		change plan.FileChange
		want   string
	}{
		{"one item", plan.FileChange{Path: path, Units: []plan.Unit{{Path: path, Items: both[:1]}}}, "commit-style edited by hand in Claude Code"},
		{"several items", plan.FileChange{Path: path, Units: []plan.Unit{{Path: path, Items: both}}}, "~/.claude/CLAUDE.md edited by hand in Claude Code"},
		{"several items being removed", plan.FileChange{Path: path, Removed: []manifest.Entry{{Path: path, Items: both}}}, "~/.claude/CLAUDE.md edited by hand in Claude Code"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := viewOf(driftFixture(c.change), finding)
			if len(v.Rows) != 1 || v.Rows[0].Text != c.want {
				t.Errorf("rows %+v, want %q", v.Rows, c.want)
			}
		})
	}
}

func TestKnownLinesMarkWhatAnAgentTakesPartly(t *testing.T) {
	finding := drift.Finding{Kind: drift.KindUnsupported, Tool: adapter.Antigravity, Item: driftDeny, Name: "no-curl-pipe", Detail: "not enforced in the Antigravity App and IDE"}
	unit := plan.Unit{Tool: adapter.Antigravity, Items: []library.ID{driftDeny}}

	partly := viewOf(driftFixture(plan.FileChange{Units: []plan.Unit{unit}}), finding)
	if len(partly.Known) != 1 || partly.Known[0].Mark != KnownPartly || !strings.Contains(renderDrift(partly), "enforces 1 deny partly") {
		t.Errorf("known %+v", partly.Known)
	}
	blocked := viewOf(driftFixture(plan.FileChange{Units: []plan.Unit{unit}, Blocked: plan.ReasonSymlinked + "x"}), finding)
	if len(blocked.Known) != 1 || blocked.Known[0].Mark != KnownCannot {
		t.Errorf("an item in a blocked file: known %+v", blocked.Known)
	}
}

func TestDriftViewKeptAdoptedCopyIsNotADecision(t *testing.T) {
	finding := drift.Finding{Kind: drift.KindInfo, Tool: adapter.OpenCode, Item: driftServer, Name: "search", Copy: inHome("mine.md"), OverridesHash: "abc", Detail: adoptedReason()}
	source := driftFixture()
	source.kept = policy.KeptCopies{List: []policy.KeptCopy{{ItemID: driftServer, Copy: finding.Copy, Overrides: "abc"}}}
	v := viewOf(source, finding)
	if len(v.Rows) != 0 || len(v.Known) != 1 || v.Known[0].Mark != KnownNote {
		t.Errorf("rows %+v known %+v", v.Rows, v.Known)
	}
}

func TestKnownLinesNameProjectAndSharedFindings(t *testing.T) {
	v := viewOf(driftFixture(),
		drift.Finding{Kind: drift.KindOnlyIn, Tool: "codex,cursor", Name: "Style", Detail: "rule not in claude-code"},
		drift.Finding{Kind: drift.KindLockViolation, Item: driftRule, Name: "commit-style", Detail: "device layer overrides an item locked"},
		drift.Finding{Kind: drift.KindNeedsSetup, Tool: adapter.Cursor, Item: driftServer, Name: "search", Detail: "needs manual setup: env/API_KEY, headers/Authorization"},
	)
	want := []KnownLine{
		{Agent: "Cursor", Mark: KnownCannot, What: "1 MCP server", Cause: "needs API_KEY, headers/Authorization set"},
		{Agent: "Project", Mark: KnownNote, What: "1 rule", Cause: "commit-style: device layer overrides an item locked"},
		{Agent: "Several agents", Mark: KnownNote, Cause: "Style: rule not in claude-code"},
	}
	if !slices.Equal(v.Known, want) {
		t.Errorf("known %+v\nwant  %+v", v.Known, want)
	}
}

func TestDriftViewTextIsPrintableAndShortensHome(t *testing.T) {
	v := viewOf(driftFixture(),
		drift.Finding{Kind: drift.KindRuntimeGrant, Tool: adapter.ClaudeCode, Name: "Bash(echo \x1b[31m)"},
		drift.Finding{Kind: drift.KindLeftBehind, Tool: adapter.GeminiCLI, Path: inHome("GEMINI.md"), Detail: "still there\x1b]0;x"},
		drift.Finding{Kind: drift.KindExternal, Tool: adapter.OpenCode, Item: driftServer, Detail: "managed externally: " + inHome(".config", "opencode\u202e")},
		drift.Finding{Kind: drift.KindIgnoredFile, Tool: adapter.Codex, Path: inHome("a\n.md"), Detail: "not imported"},
	)
	out := renderDrift(v)
	for _, bad := range []string{"\x1b", "\u202e", driftHomeDir} {
		if strings.Contains(out, bad) {
			t.Errorf("report holds %q:\n%q", bad, out)
		}
	}
	if !strings.Contains(out, "~/GEMINI.md") || !strings.Contains(out, "~/.config/opencode") {
		t.Errorf("home not shown as ~:\n%s", out)
	}
}

func TestDriftLinesGolden(t *testing.T) {
	written := plan.FileChange{Path: inHome(".codex", "AGENTS.md"), Op: plan.OpUpdate, Units: []plan.Unit{{Tool: adapter.Antigravity, Items: []library.ID{driftDeny}}}}
	held := plan.FileChange{Path: inHome(".claude", "CLAUDE.md"), Op: plan.OpNoop, Blocked: plan.ReasonEditedByHand + " (section)"}
	v := viewOf(driftFixture(written, held),
		drift.Finding{Kind: drift.KindMissing, Tool: adapter.ClaudeCode, Path: held.Path},
		drift.Finding{Kind: drift.KindPending, Tool: adapter.Codex, Path: written.Path},
		drift.Finding{Kind: drift.KindHandEdit, Tool: adapter.ClaudeCode, Item: driftRule, Path: held.Path},
		drift.Finding{Kind: drift.KindHandEdit, Tool: "codex,cursor", Path: inHome("AGENTS.md"), Key: "/mcp/search", Removal: true},
		drift.Finding{Kind: drift.KindUnsupported, Tool: adapter.Antigravity, Item: driftDeny, Name: "no-curl-pipe", Detail: "not enforced in the Antigravity App and IDE"},
		drift.Finding{Kind: drift.KindUnsupported, Tool: adapter.Codex, Item: driftServer, Name: "search", Detail: "Codex has no MCP server allow list"},
		drift.Finding{Kind: drift.KindUnsupported, Tool: adapter.GeminiCLI, Item: driftRule, Path: inHome(".gemini", "GEMINI.md"), Detail: plan.ReasonHardLinked},
		drift.Finding{Kind: drift.KindAckRequired, Tool: adapter.Codex, Item: driftDeny, Name: "no-curl-pipe"},
		drift.Finding{Kind: drift.KindRuntimeGrant, Tool: adapter.ClaudeCode, Name: "Bash(git status)"},
		drift.Finding{Kind: drift.KindSymlinked, Tool: adapter.Cursor, Item: driftRule, Path: inHome(".cursor", "rules.md"), Detail: "symlinked -> elsewhere"},
		drift.Finding{Kind: drift.KindForeign, Tool: adapter.Antigravity, Name: "antigravity plugins", Detail: "installed or imported plugin; Antigravity manages it"},
		drift.Finding{Kind: drift.KindForeign, Tool: adapter.Antigravity, Name: "antigravity importer", Detail: "record of imported setups; Antigravity writes it"},
		drift.Finding{Kind: drift.KindSharedConflict, Tool: adapter.OpenCode, Name: "search", Copy: inHome("copy.json")},
		drift.Finding{Kind: drift.KindInfo, Tool: adapter.OpenCode, Name: "commit-style", Copy: inHome("mine.md"), Detail: adoptedReason()},
		drift.Finding{Kind: drift.KindUnenforcedDeny, Tool: adapter.GeminiCLI, Item: driftDeny, Path: inHome(".gemini", "policies", "deny.toml"), Detail: "symlinked -> " + inHome("dotfiles")},
		drift.Finding{Kind: drift.KindSharedConflict, Tool: adapter.OpenCode, Name: "search", Detail: "conflict: defined in " + inHome("a.json") + " with different content"},
		drift.Finding{Kind: drift.KindLeftBehind, Tool: adapter.GeminiCLI, Path: inHome(".gemini", "GEMINI.md"), Detail: "remove it there by hand"},
		drift.Finding{Kind: drift.KindInfo, Path: inHome(".agents", "skills"), Detail: "loaded twice by cursor, opencode"},
	)
	testenv.Golden(t, filepath.Join("testdata", "golden", "drift-lines.txt"), []byte(renderDrift(v)))
}

func TestBlockedSharedConflictRowNamesEveryItemOfTheFile(t *testing.T) {
	path := inHome("AGENTS.md")
	change := plan.FileChange{Path: path, Op: plan.OpNoop, Blocked: "shared file conflict", Units: []plan.Unit{{Items: []library.ID{driftRule, driftServer}}}}
	v := viewOf(driftFixture(change), drift.Finding{Kind: drift.KindSharedConflict, Tool: adapter.Codex, Item: driftRule, Path: path, Detail: "two owners"})
	want := "commit-style, search (~/AGENTS.md): two owners; exclude the item for one of those agents"
	if len(v.Rows) != 1 || v.Rows[0].Text != want {
		t.Errorf("rows %+v, want %q", v.Rows, want)
	}
}

func TestKnownLinesWithoutAnyCountLeaveNoGap(t *testing.T) {
	v := viewOf(driftFixture(), drift.Finding{Kind: drift.KindForeign, Tool: adapter.ClaudeCode, Name: "boost", Detail: "Boost regenerates it"})
	if out := renderDrift(v); !strings.Contains(out, "\n  · Claude Code  Boost regenerates it\n") {
		t.Errorf("plain report:\n%s", out)
	}
}

func TestAnAnsweredDecisionNeverClaimsEveryAgentMatches(t *testing.T) {
	grant := drift.Finding{Kind: drift.KindRuntimeGrant, Tool: adapter.ClaudeCode, Name: "Bash(git status)"}
	cases := map[string]struct{ choice, lead string }{
		"left":     {"left as it is", "In sync, apart from what you chose to leave."},
		"answered": {"added to the library", "In sync. Your answers apply when you pick Sync or Save."},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			source := driftFixture()
			source.choices = map[drift.Finding]string{grant: c.choice}

			v := viewOf(source, grant)

			if !v.InSync || v.Lead != c.lead {
				t.Errorf("in sync %v, lead %q, want %q", v.InSync, v.Lead, c.lead)
			}
			if out := renderDrift(v); !strings.HasPrefix(out, c.lead+"\n") || strings.Contains(out, "Every agent matches") {
				t.Errorf("plain report:\n%s", out)
			}
		})
	}
}

func TestDriftRowShowsItsChoice(t *testing.T) {
	v := DriftView{Lead: leadDrift, Rows: []DriftRow{{Group: DriftDecide, Text: "x", Choice: handPull}}}
	if out := renderDrift(v); !strings.Contains(out, "\n  Decide   x  chosen: Keep my edit, every agent gets it\n") {
		t.Errorf("plain report:\n%s", out)
	}
}
