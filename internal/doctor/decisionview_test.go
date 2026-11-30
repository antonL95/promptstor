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
	"github.com/antonL95/promptstor/internal/paths"
)

const (
	decideLater   = "Decide later (this file is not synced until then)"
	keepMyEdit    = "Keep my edit, every agent gets it"
	putBack       = "Put the library version back"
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
				editedClaude(t, env)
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
		if v.Position != "1 of 1" || v.Title != "~/.claude/CLAUDE.md was edited by hand" || v.Where != "in ~/.claude/CLAUDE.md, Claude Code" {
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
	if ack.view.Title != "Codex needs your OK for the deny secrets" || ack.view.Detail == "" || ack.view.Library != "" || ack.view.Edit != "" {
		t.Errorf("view %+v", ack.view)
	}
	if !slices.Equal(ack.options, []string{"Yes", "No"}) || ack.def != 1 {
		t.Errorf("options %q default %d, want No", ack.options, ack.def)
	}
	for at, want := range []string{putBack, "yes", "no"} {
		if got := p.drifts[len(p.drifts)-1].Rows[at].Choice; got != want {
			t.Errorf("row %d chose %q, want %q", at, got, want)
		}
	}
}

func TestSecretFollowUpKeepsTheHeader(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	write(t, claudeMD(env), strings.Replace(read(t, claudeMD(env)), "before every commit.", "before every commit.\nUse API_TOKEN=fixture-literal-value-0000 here.", 1))
	p := decidingWith(t, keepMyEdit, "No")

	decide(t, env, p)

	if len(p.got) != 2 {
		t.Fatalf("decisions %+v", p.got)
	}
	first, again := p.got[0].view, p.got[1]
	want := doctor.DecisionView{Position: first.Position, Title: first.Title, Where: first.Where, Detail: "Keep it anyway?"}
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
		"1 of 1  ~/.claude/CLAUDE.md was edited by hand\n  in ~/.claude/CLAUDE.md, Claude Code\n",
		"--- library\n+++ your edit\n",
		"\n-",
		"\n+Run the full test suite twice",
		"  1) " + decideLater + "\n  2) " + keepMyEdit + "\n  3) " + putBack + "\n",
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
		return strings.HasPrefix(q, "1 of 1  ~/.claude/CLAUDE.md was edited by hand\n")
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

	if !strings.Contains(out.String(), "~/.claude/CLAUDE.md was edited by hand (in ~/.claude/CLAUDE.md, Claude Code): "+decideLater+" (--yes)\n") {
		t.Errorf("output:\n%s", out.String())
	}
	if strings.Contains(out.String(), "+++ your edit") {
		t.Errorf("--yes prints the diff:\n%s", out.String())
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
