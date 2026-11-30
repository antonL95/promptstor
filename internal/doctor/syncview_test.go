package doctor

import (
	"slices"
	"testing"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/managed"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
)

func ruleItem(id library.ID, body string) library.Item {
	return library.Item{ID: id, Kind: library.KindRule, Name: string(id), Body: body}
}

func sectionDoc(t *testing.T, body string) []byte {
	t.Helper()
	doc, err := managed.SetSection(nil, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestSyncViewDescribesEachFile(t *testing.T) {
	deny := library.Item{ID: "deny", Kind: library.KindPermission, Name: "secrets", Portable: &library.PortablePermission{DenyPaths: []string{"~/.ssh/**"}}}
	source := driftSource{home: "/home/u", items: map[library.ID]library.Item{
		"one":   ruleItem("one", "## One\n\nShort.\n"),
		"two":   ruleItem("two", "## Two\n\nNew words.\n"),
		"skill": {ID: "skill", Kind: library.KindSkill, Name: "review"},
		"deny":  deny,
	}}
	const claude, codex = "/home/u/.claude/CLAUDE.md", "/home/u/.codex/AGENTS.md"
	const settings, skill = "/home/u/.claude/settings.json", "/home/u/.claude/skills/review/SKILL.md"
	const gone, plain = "/home/u/.gemini/GEMINI.md", "/home/u/.config/opencode/opencode.jsonc"
	updated := "## One\n\nShort.\n\n## Two\n\nNew words.\n"
	element := func(value string) plan.Unit {
		return plan.Unit{Tool: "claude-code", Path: settings, Kind: manifest.UnitJSONElement, Key: "/permissions/deny@=" + value, Content: []byte(`"` + value + `"`), Items: []library.ID{"deny"}}
	}
	changes := []plan.FileChange{
		{Path: claude, Op: plan.OpUpdate, Exists: true, Before: sectionDoc(t, "## One\n\nShort.\n\n## Two\n\nOld words.\n"),
			Units: []plan.Unit{{Tool: "claude-code", Path: claude, Kind: manifest.UnitSection, Content: []byte(updated), Items: []library.ID{"one", "two"}}}},
		{Path: codex, Op: plan.OpCreate,
			Units: []plan.Unit{{Tool: "codex", Path: codex, Kind: manifest.UnitSection, Content: []byte(updated), Items: []library.ID{"one", "two"}}}},
		{Path: settings, Op: plan.OpUpdate, Exists: true, Before: []byte(`{"permissions":{"deny":["Keep"]}}`),
			Units: []plan.Unit{element("Read(~/.ssh/**)"), element("Edit(~/.ssh/**)"),
				{Tool: "claude-code", Path: settings, Kind: manifest.UnitJSONElement, Key: "/permissions/deny@=Keep", Content: []byte(`"Keep"`), Items: []library.ID{"skill"}}}},
		{Path: skill, Op: plan.OpCreate,
			Units: []plan.Unit{{Tool: "claude-code", Path: skill, Kind: manifest.UnitFile, Content: []byte("x\n"), Items: []library.ID{"skill"}}}},
		{Path: gone, Op: plan.OpUpdate, Exists: true, Before: sectionDoc(t, "old\n"),
			Removed: []manifest.Entry{{Tool: "gemini-cli", Path: gone, Unit: manifest.UnitSection, Items: []library.ID{"deleted"}}}},
		{Path: plain, Op: plan.OpUpdate, Exists: true, Before: []byte(`{}`),
			Units: []plan.Unit{{Tool: "opencode", Path: plain, Kind: manifest.UnitJSONElement, Key: "/instructions@=a.md", Content: []byte(`"a.md"`)}}},
		{Path: "/home/u/blocked.md", Op: plan.OpNoop, Blocked: plan.ReasonEditedByHand},
		{Path: "/home/u/same.md", Op: plan.OpNoop},
	}
	var recorded manifest.Manifest
	recorded.Put(manifest.Entry{Tool: "claude-code", Path: claude, Unit: manifest.UnitSection, Items: []library.ID{"one", "two"}})

	got := syncView(source, changes, recorded)

	want := []SyncFile{
		{Agent: "Claude Code", Dir: "~/.claude/", Name: "CLAUDE.md", Change: "1 rule updated"},
		{Agent: "Claude Code", Dir: "~/.claude/", Name: "settings.json", Change: "+1 deny"},
		{Agent: "Claude Code", Dir: "~/.claude/skills/review/", Name: "SKILL.md", Change: "1 skill added"},
		{Agent: "Codex", Dir: "~/.codex/", Name: "AGENTS.md", Change: "2 rules added"},
		{Agent: "Gemini CLI", Dir: "~/.gemini/", Name: "GEMINI.md", Change: "1 section removed"},
		{Agent: "opencode", Dir: "~/.config/opencode/", Name: "opencode.jsonc", Change: "updated"},
	}
	if !slices.Equal(got.Files, want) {
		t.Errorf("files\n%q\nwant\n%q", got.Files, want)
	}
	if got.Title() != "Ready to sync 6 files" {
		t.Errorf("title %q", got.Title())
	}
}

func TestSyncViewCountsRulesThatLeaveASection(t *testing.T) {
	const path = "/home/u/.codex/AGENTS.md"
	source := driftSource{home: "/home/u", items: map[library.ID]library.Item{"one": ruleItem("one", "## One\n\nShort.\n")}}
	changes := []plan.FileChange{{Path: path, Op: plan.OpUpdate, Exists: true, Before: sectionDoc(t, "## One\n\nShort.\n\n## Gone\n\nBye.\n"),
		Units: []plan.Unit{{Tool: "codex", Path: path, Kind: manifest.UnitSection, Content: []byte("## One\n\nShort.\n"), Items: []library.ID{"one"}}}}}
	var recorded manifest.Manifest
	recorded.Put(manifest.Entry{Tool: "codex", Path: path, Unit: manifest.UnitSection, Items: []library.ID{"deleted", "one"}})

	got := syncView(source, changes, recorded)

	if len(got.Files) != 1 || got.Files[0].Change != "1 rule removed" || got.Title() != "Ready to sync 1 file" {
		t.Errorf("%q %q", got.Title(), got.Files)
	}
}

func TestSyncViewDoesNotHideAnUpdateItCannotAttribute(t *testing.T) {
	const path = "/home/u/AGENTS.md"
	source := driftSource{home: "/home/u", items: map[library.ID]library.Item{
		"one": ruleItem("one", "## One\n\nNew words.\n"),
		"new": ruleItem("new", "## New\n\nAdded.\n"),
	}}
	changes := []plan.FileChange{{Path: path, Op: plan.OpUpdate, Exists: true, Before: sectionDoc(t, "## One\n\n(manual)\n\nOld words.\n"),
		Units: []plan.Unit{{Tool: "agents.md", Path: path, Kind: manifest.UnitSection, Content: []byte("## One\n\n(manual)\n\nNew words.\n\n## New\n\nAdded.\n"), Items: []library.ID{"one", "new"}}}}}
	var recorded manifest.Manifest
	recorded.Put(manifest.Entry{Tool: "agents.md", Path: path, Unit: manifest.UnitSection, Items: []library.ID{"one"}})

	got := syncView(source, changes, recorded)

	if len(got.Files) != 1 || got.Files[0].Change != "1 rule added, updated" {
		t.Errorf("files %q", got.Files)
	}
}

func TestSyncViewCountsOneRemovedItemOnce(t *testing.T) {
	const path = "/home/u/.claude/settings.json"
	element := func(value string) manifest.Entry {
		return manifest.Entry{Tool: "claude-code", Path: path, Unit: manifest.UnitJSONElement, Key: "/permissions/deny@=" + value, Items: []library.ID{"deleted"}}
	}
	changes := []plan.FileChange{{Path: path, Op: plan.OpUpdate, Exists: true, Removed: []manifest.Entry{element("Read(x)"), element("Edit(x)")}}}

	got := syncView(driftSource{home: "/home/u"}, changes, manifest.Manifest{})

	if len(got.Files) != 1 || got.Files[0].Change != "1 item removed" {
		t.Errorf("files %q", got.Files)
	}
}

func TestClosingKeepsTheFixByHandLineBesideWhatWasDeclined(t *testing.T) {
	ack := drift.Finding{Kind: drift.KindAckRequired, Tool: "codex", Item: "a"}
	st := &reviewState{report: drift.Report{Findings: []drift.Finding{ack}}, choices: map[drift.Finding]string{ack: choiceNo}}

	got := st.closing([]DriftRow{{Group: DriftDecide}, {Group: DriftFixByHand}})

	want := "\nNothing synced. 1 item still needs your OK.\n\nThe Fix by hand rows are yours to fix; PromptStor cannot repair them.\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	alone := (&reviewState{}).closing([]DriftRow{{Group: DriftFixByHand}})
	if want := "\nNothing PromptStor can do here; fix these by hand.\n"; alone != want {
		t.Errorf("alone %q, want %q", alone, want)
	}
}

func TestClosingLineForWhatWasDeclined(t *testing.T) {
	ack := func(tool string, id library.ID) drift.Finding {
		return drift.Finding{Kind: drift.KindAckRequired, Tool: tool, Item: id}
	}
	conflict := drift.Finding{Kind: drift.KindSharedConflict, Tool: "codex", Item: "one"}
	items := map[library.ID]library.Item{
		"a": {ID: "a", Kind: library.KindPermission, Portable: &library.PortablePermission{DenyPaths: []string{"x"}}},
		"b": {ID: "b", Kind: library.KindPermission, Portable: &library.PortablePermission{DenyPaths: []string{"y"}}},
	}
	cases := map[string]struct {
		findings []drift.Finding
		answer   string
		want     string
	}{
		"one deny for two agents": {[]drift.Finding{ack("codex", "a"), ack("gemini-cli", "a")}, choiceNo, "\nNothing synced. 1 deny still needs your OK.\n"},
		"two denies":              {[]drift.Finding{ack("codex", "a"), ack("codex", "b")}, choiceNo, "\nNothing synced. 2 denies still need your OK.\n"},
		"a copy left alone":       {[]drift.Finding{conflict}, choiceNo, "\nNothing synced. What you answered No to stays as it is.\n"},
		"nothing declined":        {[]drift.Finding{ack("codex", "a")}, choiceAckGiven, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st := &reviewState{report: drift.Report{Findings: c.findings}, source: driftSource{items: items}, choices: map[drift.Finding]string{}}
			for _, f := range c.findings {
				st.choices[f] = c.answer
			}

			if got := st.declinedClosing(); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestSyncViewTextIsPrintable(t *testing.T) {
	const path = "/home/u/a\x1b]0;x\x07/b\x07.md"
	changes := []plan.FileChange{{Path: path, Op: plan.OpCreate, Units: []plan.Unit{{Tool: "x\x1b", Path: path, Kind: manifest.UnitFile, Content: []byte("x")}}}}

	got := syncView(driftSource{home: "/home/u"}, changes, manifest.Manifest{})

	f := got.Files[0]
	for _, text := range []string{f.Agent, f.Dir, f.Name} {
		if text != printable(text) {
			t.Errorf("not printable: %q", text)
		}
	}
}
