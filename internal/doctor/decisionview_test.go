package doctor_test

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/testenv"
)

const (
	decideLater   = "Decide later (this file is not synced until then)"
	keepMyEdit    = "Keep my edit, every agent gets it"
	putBack       = "Put the library version back"
	putBackHeld   = "Put the library version back (nothing is written while this item is held back)"
	stopManaged   = "Keep my edit, PromptStor stops managing it here"
	removeAnyway  = "Remove it anyway"
	updateRecords = "Update PromptStor's records (no files change)"
)

type decided struct {
	view    doctor.DecisionView
	options []string
	def     int
}

type deciding struct {
	*presenting
	replies []string
	prefer  string
	got     []decided
}

func decidingWith(t *testing.T, replies ...string) *deciding {
	t.Helper()
	return &deciding{presenting: present(t), replies: replies}
}

func (p *deciding) Drift(v doctor.DriftView, actions []string, _ int) (int, error) {
	p.drifts = append(p.drifts, v)
	p.menus = append(p.menus, slices.Clone(actions))
	if at := optionStarting(actions, "Decide "); at >= 0 && len(p.got) == 0 {
		return at, nil
	}
	return slices.Index(actions, cancel), nil
}

func (p *deciding) Decide(v doctor.DecisionView, options []string, def int) (int, error) {
	p.got = append(p.got, decided{v, slices.Clone(options), def})
	if at := slices.Index(options, p.prefer); at >= 0 {
		return at, nil
	}
	if len(p.replies) == 0 {
		return def, nil
	}
	reply := p.replies[0]
	p.replies = p.replies[1:]
	if at := slices.Index(options, reply); at >= 0 {
		return at, nil
	}
	return 0, fmt.Errorf("decision %q has no option %q in %q", v.Title, reply, options)
}

func decide(t *testing.T, env paths.Env, p *deciding) {
	t.Helper()
	if _, err := doctor.Run(newEngine(t, env), p, p.out, doctor.Options{}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, p.out.String())
	}
}

func syncedClaudeServer(t *testing.T) (paths.Env, string) {
	t.Helper()
	env := fixtureHome(t)
	config := filepath.Join(env.Home, ".claude.json")
	write(t, config, `{"mcpServers":{"tracker":{"type":"stdio","command":"example-tracker","args":["--verbose"],"env":{"MODE":"readonly"}}}}`)
	firstRun(t, env)
	return env, config
}

func TestHandEditOptionsSayWhatHappens(t *testing.T) {
	cases := map[string]struct {
		removed bool
		options []string
	}{
		"edited":  {options: []string{decideLater, keepMyEdit, putBack}},
		"removed": {removed: true, options: []string{decideLater, stopManaged, removeAnyway}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env := fixtureHome(t)
			firstRun(t, env)
			if c.removed {
				skill := filepath.Join(env.Home, ".agents", "skills", "release-notes", "SKILL.md")
				write(t, skill, read(t, skill)+"Edited by hand.\n")
				if err := os.RemoveAll(filepath.Join(env.LibraryDir(), "skills", "release-notes")); err != nil {
					t.Fatal(err)
				}
			} else {
				write(t, claudeSkill(env), read(t, claudeSkill(env))+"Edited by hand.\n")
			}
			p := decidingWith(t)

			decide(t, env, p)

			if len(p.got) == 0 || !slices.Equal(p.got[0].options, c.options) || p.got[0].def != 0 {
				t.Errorf("decisions %+v, want options %q with the first as default", p.got, c.options)
			}
		})
	}
}

func TestDecisionViewShowsLibraryAndEdit(t *testing.T) {
	t.Run("text unit", func(t *testing.T) {
		env := fixtureHome(t)
		firstRun(t, env)
		editedClaude(t, env)
		p := decidingWith(t)

		decide(t, env, p)

		if len(p.got) != 1 {
			t.Fatalf("decisions %+v", p.got)
		}
		v := p.got[0].view
		if v.Position != "1 of 1" || v.Title != "Your rules in ~/.claude/CLAUDE.md were edited by hand" || v.Where != "Claude Code" {
			t.Errorf("header %q / %q / %q", v.Position, v.Title, v.Where)
		}
		if !strings.Contains(v.Library, "before every commit") || strings.Contains(v.Library, "twice") || !strings.Contains(v.Edit, "twice") {
			t.Errorf("library:\n%s\nedit:\n%s", v.Library, v.Edit)
		}
		if v.Removed || v.Detail != "" {
			t.Errorf("removed %v, detail %q", v.Removed, v.Detail)
		}
		if strings.Contains(v.Edit, "<!-- promptstor") {
			t.Errorf("the edit holds the markers:\n%s", v.Edit)
		}
	})
	t.Run("JSON key", func(t *testing.T) {
		env, config := syncedClaudeServer(t)
		write(t, config, strings.Replace(read(t, config), "--verbose", "--quiet", 1))
		p := decidingWith(t)

		decide(t, env, p)

		if len(p.got) != 1 {
			t.Fatalf("decisions %+v", p.got)
		}
		v := p.got[0].view
		if v.Title != "tracker was edited by hand" || v.Where != "in ~/.claude.json /mcpServers/tracker, Claude Code" {
			t.Errorf("header %q / %q", v.Title, v.Where)
		}
		for what, side := range map[string]struct{ text, argument string }{"library": {v.Library, "--verbose"}, "edit": {v.Edit, "--quiet"}} {
			if !strings.Contains(side.text, "\n    \""+side.argument+"\"\n") || !strings.HasPrefix(side.text, "{\n") {
				t.Errorf("%s is not the rendered value:\n%s", what, side.text)
			}
		}
	})
}

func TestRemovedEditShowsRemovedBox(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	skill := filepath.Join(env.Home, ".agents", "skills", "release-notes", "SKILL.md")
	write(t, skill, read(t, skill)+"Edited by hand.\n")
	if err := os.RemoveAll(filepath.Join(env.LibraryDir(), "skills", "release-notes")); err != nil {
		t.Fatal(err)
	}
	p := decidingWith(t)

	decide(t, env, p)

	if len(p.got) == 0 {
		t.Fatal("nothing was asked")
	}
	if v := p.got[0].view; !v.Removed || v.Library != "" || !strings.Contains(v.Edit, "Edited by hand.") {
		t.Errorf("view %+v", v)
	}
}

func TestDecisionScreensNeverShowASecret(t *testing.T) {
	const literal = "fixture-literal-value-0000"
	cases := map[string]func(t *testing.T) paths.Env{
		"added to a text unit": func(t *testing.T) paths.Env {
			env := fixtureHome(t)
			firstRun(t, env)
			write(t, claudeMD(env), strings.Replace(read(t, claudeMD(env)), "before every commit.", "before every commit.\nUse API_TOKEN="+literal+" here.", 1))
			return env
		},
		"added to a JSON key": func(t *testing.T) paths.Env {
			env, config := syncedClaudeServer(t)
			write(t, config, strings.Replace(read(t, config), `"readonly"`, `"readonly","API_TOKEN":"`+literal+`"`, 1))
			return env
		},
	}
	for name, home := range cases {
		t.Run(name, func(t *testing.T) {
			env := home(t)
			p := decidingWith(t)

			decide(t, env, p)

			if len(p.got) == 0 {
				t.Fatal("nothing was asked")
			}
			v := p.got[0].view
			if shown := fmt.Sprintf("%+v", v); strings.Contains(shown, literal) || v.Edit != "(secret, not shown)" {
				t.Errorf("view %s", shown)
			}
			s := &script{}
			var out bytes.Buffer
			m := picking(nil, "Decide ", cancel)
			m.script = s
			if _, err := doctor.Run(newEngine(t, env), m, &out, doctor.Options{}); err != nil {
				t.Fatal(err)
			}
			if asked := strings.Join(s.asked, "\n"); strings.Contains(asked, literal) {
				t.Errorf("the plain question shows the secret:\n%s", asked)
			}
		})
	}
}

func TestDecisionsCountThemselvesAndUseOneShape(t *testing.T) {
	env := driftedHome(t)
	p := decidingWith(t, putBack, "Yes", "No")

	decide(t, env, p)

	var positions []string
	for _, got := range p.got {
		positions = append(positions, got.view.Position)
	}
	if !slices.Equal(positions, []string{"1 of 3", "2 of 3", "3 of 3"}) {
		t.Fatalf("positions %q", positions)
	}
	ack := p.got[1]
	if ack.view.Title != "Codex needs your OK for the deny secrets" || !strings.HasSuffix(ack.view.Detail, ". Yes accepts that, and Codex gets only what it can express.") || ack.view.Library != "" || ack.view.Edit != "" {
		t.Errorf("view %+v", ack.view)
	}
	if !slices.Equal(ack.options, []string{"Yes", "No"}) || ack.def != 1 {
		t.Errorf("options %q default %d, want No", ack.options, ack.def)
	}
	for at, want := range []string{putBack, "OK given", "left as it is"} {
		if got := p.drifts[len(p.drifts)-1].Rows[at].Choice; got != want {
			t.Errorf("row %d chose %q, want %q", at, got, want)
		}
	}
}

func TestSecretFollowUpKeepsTheHeader(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	write(t, claudeMD(env), strings.Replace(read(t, claudeMD(env)), "before every commit.", "before every commit.\nUse API_TOKEN=fixture-literal-value-0000 here.", 1))
	p := decidingWith(t, "Keep my edit, the library takes it", "No")
	shareRuleWithClaudeOnly(t, env)

	decide(t, env, p)

	if len(p.got) != 2 {
		t.Fatalf("decisions %+v", p.got)
	}
	first, again := p.got[0].view, p.got[1]
	if !strings.HasPrefix(again.view.Detail, "Yes stores it in ~/") || !strings.Contains(again.view.Detail, " and keeps the item only in Claude Code.") || !strings.HasSuffix(again.view.Detail, " Keep it anyway?") || !strings.Contains(again.view.Detail, "Codex") {
		t.Errorf("detail %q", again.view.Detail)
	}
	want := doctor.DecisionView{Position: first.Position, Title: first.Title, Where: first.Where, Detail: again.view.Detail}
	if again.view != want || !slices.Equal(again.options, []string{"Yes", "No"}) || again.def != 1 {
		t.Errorf("follow up %+v, want %+v", again, want)
	}
}

func TestCopyDecisionsSayWhatYesDoes(t *testing.T) {
	env, linked, jsonc := adoptedCopyBesideDotfiles(t)
	p := decidingWith(t)

	decide(t, env, p)

	if len(p.got) != 1 {
		t.Fatalf("decisions %+v", p.got)
	}
	want := doctor.DecisionView{
		Position: "1 of 1",
		Title:    "Stop managing tracker?",
		Where:    "in " + shown(env, jsonc) + ", opencode",
		Detail:   "The text stays and keeps overriding " + shown(env, linked) + ".",
	}
	if p.got[0].view != want || p.got[0].def != 1 {
		t.Errorf("view %+v default %d, want %+v", p.got[0].view, p.got[0].def, want)
	}
}

func TestPlainDecisionShowsTitleWhereAndDiff(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	editedClaude(t, env)
	var out bytes.Buffer
	answers := strings.NewReader("1\n1\n")
	p := doctor.LinePrompter(answers, &out, true, false)

	if _, err := doctor.Run(newEngine(t, env), p, &out, doctor.Options{}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}

	for _, want := range []string{
		"1 of 1  Your rules in ~/.claude/CLAUDE.md were edited by hand\n  Claude Code\n",
		"--- library\n+++ your edit\n",
		"\n-",
		"\n+Run the full test suite twice",
		"  1) " + decideLater + "\n  2) Keep my edit, the library takes it\n  3) " + putBack + "\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestADecisionQuestionStartsWithItsTitle(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	editedClaude(t, env)
	m := picking(nil, "Decide ")

	run(t, env, m, doctor.Options{Details: true})

	if !slices.ContainsFunc(m.asked, func(q string) bool {
		return strings.HasPrefix(q, "1 of 1  Your rules in ~/.claude/CLAUDE.md were edited by hand\n")
	}) {
		t.Errorf("asked %q", m.asked)
	}
}

func TestYesAsksWithoutPrintingTheDiff(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	editedClaude(t, env)
	var out bytes.Buffer

	if _, err := doctor.Run(newEngine(t, env), doctor.LinePrompter(strings.NewReader(""), &out, false, true), io.Discard, doctor.Options{Yes: true}); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "Your rules in ~/.claude/CLAUDE.md were edited by hand (Claude Code): "+decideLater+" (--yes)\n") {
		t.Errorf("output:\n%s", out.String())
	}
	if strings.Contains(out.String(), "+++ your edit") {
		t.Errorf("--yes prints the diff:\n%s", out.String())
	}
}

func shareRuleWithClaudeOnly(t *testing.T, env paths.Env) {
	t.Helper()
	limitTargets(t, env, library.KindRule, "Style", "claude-code")
}

func limitTargets(t *testing.T, env paths.Env, kind library.Kind, name string, tools ...string) {
	t.Helper()
	it, found := libraryItem(t, env, kind, name)
	if !found {
		t.Fatalf("setup: no %s %q in the library", kind, name)
	}
	it.Targets = library.Targets{Include: tools}
	if _, err := library.WriteItem(env.LibraryDir(), it); err != nil {
		t.Fatal(err)
	}
	if _, _, err := newEngine(t, env).Sync("", plan.Options{}); err != nil {
		t.Fatal(err)
	}
}

func claudeSkill(env paths.Env) string {
	return filepath.Join(env.Home, ".claude", "skills", "release-notes", "SKILL.md")
}

func TestKeepLabelSaysWhoGetsTheEdit(t *testing.T) {
	const secretLine = "Use API_TOKEN=fixture-literal-value-0000 here.\n"
	edit := func(t *testing.T, path, from, to string) {
		t.Helper()
		before := read(t, path)
		if !strings.Contains(before, from) {
			t.Fatalf("setup: %s lacks %q:\n%s", path, from, before)
		}
		write(t, path, strings.Replace(before, from, to, 1))
	}
	cases := map[string]struct {
		change func(t *testing.T, env paths.Env)
		label  string
	}{
		"every agent": {
			change: func(t *testing.T, env paths.Env) {
				edit(t, claudeSkill(env), "by area.", "by area and date.")
			},
			label: keepMyEdit,
		},
		"limited by targets": {
			change: func(t *testing.T, env paths.Env) {
				limitTargets(t, env, library.KindSkill, "release-notes", "claude-code", "codex")
				edit(t, claudeSkill(env), "by area.", "by area and date.")
			},
			label: "Keep my edit, Claude Code and Codex get it",
		},
		"a secret": {
			change: func(t *testing.T, env paths.Env) {
				edit(t, claudeSkill(env), "by area.\n", "by area.\n"+secretLine)
			},
			label: "Keep my edit, only Claude Code gets it",
		},
		"items with different receivers": {
			change: func(t *testing.T, env paths.Env) {
				shareRuleWithClaudeOnly(t, env)
				edit(t, claudeMD(env), "before every commit", "twice")
			},
			label: "Keep my edit, the library takes it",
		},
		"cannot be read back": {
			change: func(t *testing.T, env paths.Env) {
				edit(t, claudeMD(env), "## Testing", "## Tests")
			},
			label: "Keep my edit (not possible here: it cannot be read back into the library)",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env := fixtureHome(t)
			firstRun(t, env)
			c.change(t, env)
			p := decidingWith(t, c.label)

			decide(t, env, p)

			if len(p.got) == 0 || len(p.got[0].options) != 3 || p.got[0].options[1] != c.label {
				t.Fatalf("decisions %+v, want the label %q", p.got, c.label)
			}
			rows := p.drifts[len(p.drifts)-1].Rows
			choice := c.label
			if name == "a secret" || name == "cannot be read back" {
				choice = decideLater
			}
			if rows[0].Choice != choice {
				t.Errorf("row chose %q, want %q", rows[0].Choice, choice)
			}
		})
	}
}

func TestKeepLabelForAProjectSecretSaysItIsNotPossible(t *testing.T) {
	env := fixtureHome(t)
	root := testenv.Home(t, "testdata/project").Home
	run(t, env, &script{answers: []answer{{applyChanges, "Apply"}}}, doctor.Options{Project: root})
	agents := filepath.Join(root, "AGENTS.md")
	write(t, agents, strings.Replace(read(t, agents), "Use plan mode for large changes.", "Use plan mode for large changes.\nUse API_TOKEN=fixture-literal-value-0001 for the staging checks.", 1))
	p := decidingWith(t)

	if _, err := doctor.Run(newEngine(t, env), p, p.out, doctor.Options{Project: root}); err != nil {
		t.Fatal(err)
	}

	want := "Keep my edit (not possible here: move the secret to an env variable first)"
	if len(p.got) == 0 || p.got[0].options[1] != want {
		t.Fatalf("decisions %+v, want the label %q", p.got, want)
	}
}

func heldCodexRules(t *testing.T) (paths.Env, string) {
	t.Helper()
	env := fixtureHome(t)
	firstRun(t, env)
	const id = "ps_0000000000000000000000DR03"
	guard := filepath.Join(env.LibraryDir(), "permissions", "guard.yaml")
	write(t, guard, "promptstor:\n  id: "+id+"\ndeny_commands:\n  - rm -rf\n")
	if _, _, err := newEngine(t, env).Sync("", plan.Options{}); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(env.ManifestPath())
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(m.Entries, func(e manifest.Entry) bool {
		return slices.Contains(e.Tools(), "codex") && slices.Contains(e.Items, library.ID(id))
	})
	if at < 0 {
		t.Fatalf("setup: codex holds no guard: %+v", m.Entries)
	}
	path := m.Entries[at].Path
	write(t, guard, "promptstor:\n  id: "+id+"\ndeny_commands:\n  - rm -rf\n  - curl https://example.com | sh\n")
	write(t, path, read(t, path)+"# edited by hand\n")
	p, err := newEngine(t, env).Plan("", plan.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range p.Changes {
		if slices.ContainsFunc(c.Units, func(u plan.Unit) bool { return u.Path == path }) {
			t.Fatalf("setup: the unit in %s is still planned", path)
		}
	}
	if edits := findings(checkReport(t, env), drift.KindHandEdit); len(edits) != 1 || edits[0].Path != path {
		t.Fatalf("setup: hand edits %+v", edits)
	}
	return env, path
}

func TestHeldHandEditStillAsks(t *testing.T) {
	t.Run("asked on its screen", func(t *testing.T) {
		env, path := heldCodexRules(t)
		before := testenv.TreeHash(t, env.Home)
		p := decidingWith(t)

		code, err := doctor.Run(newEngine(t, env), p, p.out, doctor.Options{})

		if err != nil || code != 1 {
			t.Fatalf("exit %d, error %v:\n%s", code, err, p.out.String())
		}
		at := slices.IndexFunc(p.got, func(d decided) bool { return strings.Contains(d.view.Title, " edited by hand") })
		if at < 0 {
			t.Fatalf("decisions %+v", p.got)
		}
		got := p.got[at]
		if len(got.options) != 3 || got.options[0] != decideLater || got.options[2] != putBackHeld || got.def != 0 {
			t.Errorf("options %q default %d", got.options, got.def)
		}
		if !strings.Contains(got.view.Edit, "# edited by hand") || !got.view.Held || got.view.Library != "" || !strings.Contains(got.view.Where, shown(env, path)) {
			t.Errorf("view %+v", got.view)
		}
		if testenv.TreeHash(t, env.Home) != before {
			t.Error("the home changed")
		}
	})
	t.Run("put back says nothing is written", func(t *testing.T) {
		env, path := heldCodexRules(t)
		edited := read(t, path)
		p := decidingWith(t)
		p.prefer = putBackHeld

		code, err := doctor.Run(newEngine(t, env), p, p.out, doctor.Options{})

		if err != nil || code != 0 {
			t.Fatalf("exit %d, error %v:\n%s", code, err, p.out.String())
		}
		rows := p.drifts[len(p.drifts)-1].Rows
		if !slices.ContainsFunc(rows, func(row doctor.DriftRow) bool { return row.Choice == putBackHeld }) {
			t.Errorf("rows %+v lack the choice %q", rows, putBackHeld)
		}
		if read(t, path) != edited {
			t.Error("the held file changed")
		}
	})
	for name, opt := range map[string]doctor.Options{"yes": {Yes: true}, "json": {JSON: true, Yes: true}} {
		t.Run(name, func(t *testing.T) {
			env, _ := heldCodexRules(t)
			before := testenv.TreeHash(t, env.Home)

			out, code := run(t, env, doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true), opt)

			if code != 1 {
				t.Errorf("exit %d, want 1:\n%s", code, out)
			}
			if testenv.TreeHash(t, env.Home) != before {
				t.Error("the home changed")
			}
		})
	}
}

func TestJSONBuildsNoViews(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	write(t, claudeSkill(env), read(t, claudeSkill(env))+"Use API_TOKEN=fixture-literal-value-0000 here.\n")
	s := &offering{}

	run(t, env, s, doctor.Options{JSON: true, Yes: true})

	if len(s.offered) != 1 || !slices.Equal(s.offered[0], []string{decideLater, keepMyEdit, putBack}) {
		t.Errorf("options %q, want the unchanged list built without reading the edit", s.offered)
	}
}

type offering struct {
	script
	offered [][]string
}

func (o *offering) Select(_ string, opts []string, def int) (int, error) {
	o.offered = append(o.offered, slices.Clone(opts))
	return def, nil
}

func TestPlainPromptTakesYAndN(t *testing.T) {
	for answer, want := range map[string]int{"y": 0, "n": 1, "Y": 0, "ye": 0} {
		p := doctor.LinePrompter(strings.NewReader(answer+"\n"), io.Discard, true, false)

		got, err := p.Select("Go on?", []string{"Yes", "No"}, 1-want)

		if err != nil || got != want {
			t.Errorf("%q = %d, %v; want %d", answer, got, err, want)
		}
	}
	var out bytes.Buffer
	p := doctor.LinePrompter(strings.NewReader("keep\n2\n"), &out, true, false)

	got, err := p.Select("Which?", []string{"Keep one", "Keep two"}, 0)

	if err != nil || got != 1 || !strings.Contains(out.String(), "answer with a number") {
		t.Errorf("an ambiguous prefix gave %d, %v:\n%s", got, err, out.String())
	}
}

func TestRecordsOnlyMenuSaysNoFilesChange(t *testing.T) {
	env := fixByHandHome(t)
	recorded := forgottenCodexSection(t, env)
	codex := read(t, codexMD(env))
	m := picking(nil, updateRecords)

	out, code := run(t, env, m, doctor.Options{})

	if code != 0 || !recorded() || read(t, codexMD(env)) != codex || slices.Contains(m.shown[0], "Save my choices") {
		t.Errorf("exit %d, recorded %v, menus %q:\n%s", code, recorded(), m.shown, out)
	}
}
