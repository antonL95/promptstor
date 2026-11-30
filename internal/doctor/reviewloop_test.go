package doctor_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/policy"
	"github.com/antonL95/promptstor/internal/testenv"
)

type menus struct {
	*script
	picks      []string
	shown      [][]string
	ready      []string
	readyShown [][]string
}

func picking(answers []answer, picks ...string) *menus {
	return &menus{script: &script{answers: answers}, picks: picks}
}

func (m *menus) Select(q string, opts []string, def int) (int, error) {
	if q == readyQuestion {
		m.readyShown = append(m.readyShown, slices.Clone(opts))
		if len(m.ready) == 0 {
			return def, nil
		}
		pick := m.ready[0]
		m.ready = m.ready[1:]
		if at := slices.Index(opts, pick); at >= 0 {
			return at, nil
		}
		return 0, fmt.Errorf("ready menu %q has no option %q", opts, pick)
	}
	if q != whatNow {
		return m.script.Select(q, opts, def)
	}
	m.shown = append(m.shown, slices.Clone(opts))
	if len(m.picks) == 0 {
		return 0, fmt.Errorf("unexpected menu %q", opts)
	}
	pick := m.picks[0]
	m.picks = m.picks[1:]
	if at := optionStarting(opts, pick); at >= 0 {
		return at, nil
	}
	return 0, fmt.Errorf("menu %q has no option %q", opts, pick)
}

func (m *menus) asksOf(fragment string) int {
	n := 0
	for _, q := range m.asked {
		if strings.Contains(q, fragment) {
			n++
		}
	}
	return n
}

func syncedCount(out string) int {
	found := regexp.MustCompile(`✓ Synced (\d+) files?\.`).FindStringSubmatch(out)
	if found == nil {
		return 0
	}
	count, _ := strconv.Atoi(found[1])
	return count
}

func editedClaude(t *testing.T, env paths.Env) {
	t.Helper()
	write(t, claudeMD(env), strings.Replace(read(t, claudeMD(env)), "before every commit", "twice", 1))
}

func TestReviewSyncNowDecideLaterLeavesTheEditedFile(t *testing.T) {
	env := driftedHome(t)
	edited := read(t, claudeMD(env))
	codex := read(t, codexMD(env))
	m := picking(nil, "Sync the ")

	out, code := run(t, env, m, doctor.Options{})

	if code != 1 {
		t.Errorf("exit %d, want 1 while the hand edit is undecided", code)
	}
	if read(t, claudeMD(env)) != edited {
		t.Errorf("the hand edited file changed:\n%s", read(t, claudeMD(env)))
	}
	if read(t, codexMD(env)) == codex {
		t.Errorf("the other files were not synced:\n%s", out)
	}
	if m.wasAsked(handEdited) || m.wasAsked(acknowledge) || m.wasAsked("Sync now?") {
		t.Errorf("asked %q", m.asked)
	}
	acks, err := policy.LoadAcks(env.AcksPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, ack := range acks.List {
		if ack.ItemID == "ps_0000000000000000000000DR01" {
			t.Errorf("an undecided deny was acknowledged: %+v", ack)
		}
	}
	if len(m.shown) != 1 {
		t.Fatalf("menus %q", m.shown)
	}
	if label := m.shown[0][1]; !strings.HasPrefix(label, "Sync the ") || !strings.HasSuffix(label, " now, decide later") {
		t.Errorf("menu %q", m.shown[0])
	}
	if !strings.HasSuffix(out, "\n1 hand edit still waits for you; its file was not synced.\n") {
		t.Errorf("no closing line about the waiting edit:\n%s", out)
	}
}

func TestClosingLinesCountSeveralHandEdits(t *testing.T) {
	cases := map[string]struct {
		prompter func() doctor.Prompter
		yes      bool
		want     string
	}{
		"sync now": {
			prompter: func() doctor.Prompter { return picking(nil, "Sync the ") },
			want:     "\n2 hand edits still wait for you; their files were not synced.\n",
		},
		"yes": {
			prompter: func() doctor.Prompter { return doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true) },
			yes:      true,
			want:     "\n2 hand edits are left as they are; nothing is synced until they are resolved.\n",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env := driftedHome(t)
			write(t, codexMD(env), strings.Replace(read(t, codexMD(env)), "before every commit", "twice", 1))

			out, code := run(t, env, c.prompter(), doctor.Options{Yes: c.yes})

			if code != 1 || !strings.HasSuffix(out, c.want) {
				t.Errorf("exit %d, want the line %q:\n%s", code, c.want, out)
			}
		})
	}
}

func fixByHandHome(t *testing.T) paths.Env {
	t.Helper()
	env := fixtureHome(t)
	firstRun(t, env)
	linkIntoDotfiles(t, env, claudeMD(env), read(t, claudeMD(env)))
	return env
}

func TestFixByHandNeverChangesTheExitCode(t *testing.T) {
	yes := func() doctor.Prompter { return doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true) }
	picks := func(p ...string) func() doctor.Prompter {
		return func() doctor.Prompter { return picking(nil, p...) }
	}
	cases := map[string]struct {
		pending  bool
		prompter func() doctor.Prompter
		opt      doctor.Options
		synced   bool
	}{
		"only fix by hand":         {prompter: picks()},
		"only fix by hand dry run": {prompter: picks(), opt: doctor.Options{DryRun: true}},
		"only fix by hand yes":     {prompter: yes, opt: doctor.Options{Yes: true}},
		"with sync":                {pending: true, prompter: picks("Sync "), synced: true},
		"with cancel":              {pending: true, prompter: picks(cancel)},
		"with dry run":             {pending: true, prompter: picks(), opt: doctor.Options{DryRun: true}},
		"with yes":                 {pending: true, prompter: yes, opt: doctor.Options{Yes: true}, synced: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env := fixByHandHome(t)
			if c.pending {
				write(t, filepath.Join(env.LibraryDir(), "rules", "plain-language.md"), "---\npromptstor:\n  id: ps_0000000000000000000000DR02\n---\nWrite in plain language.\n")
			}

			out, code := run(t, env, c.prompter(), c.opt)

			if code != 0 {
				t.Errorf("exit %d, want 0:\n%s", code, out)
			}
			if !strings.Contains(out, "Fix by hand") {
				t.Errorf("setup: nothing to fix by hand:\n%s", out)
			}
			if name == "only fix by hand yes" && (!strings.HasSuffix(out, "\nNothing PromptStor can do here; fix these by hand.\n") || strings.Contains(out, "✓")) {
				t.Errorf("closing:\n%s", out)
			}
			if got := strings.Contains(read(t, codexMD(env)), "Write in plain language."); got != c.synced {
				t.Errorf("synced %v, want %v:\n%s", got, c.synced, out)
			}
		})
	}
}

func forgottenCodexSection(t *testing.T, env paths.Env) func() bool {
	t.Helper()
	recorded := func() bool {
		m, err := manifest.Load(env.ManifestPath())
		if err != nil {
			t.Fatal(err)
		}
		_, found := m.Get(codexMD(env), manifest.UnitSection, "")
		return found
	}
	m, err := manifest.Load(env.ManifestPath())
	if err != nil {
		t.Fatal(err)
	}
	if !recorded() {
		t.Fatal("setup: the codex section is not recorded")
	}
	m.Remove(codexMD(env), manifest.UnitSection, "")
	if err := m.Save(env.ManifestPath()); err != nil {
		t.Fatal(err)
	}
	return recorded
}

func TestSaveCoversChangesThatOnlyUpdateTheRecords(t *testing.T) {
	env := fixByHandHome(t)
	recorded := forgottenCodexSection(t, env)
	codex := read(t, codexMD(env))
	m := picking(nil, updateRecords)

	out, code := run(t, env, m, doctor.Options{})

	if code != 0 || !recorded() || read(t, codexMD(env)) != codex {
		t.Errorf("exit %d, recorded %v, menus %q:\n%s", code, recorded(), m.shown, out)
	}
	if len(m.readyShown) != 0 || !strings.HasSuffix(out, "\n✓ No agent files changed.\n") {
		t.Errorf("ready menus %q:\n%s", m.readyShown, out)
	}
}

func TestACleanReportOffersNothingForRecordsAlone(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	recorded := forgottenCodexSection(t, env)
	m := picking(nil)

	out, code := run(t, env, m, doctor.Options{})

	if code != 0 || recorded() || len(m.asked) != 0 {
		t.Errorf("exit %d, recorded %v, asked %q:\n%s", code, recorded(), m.asked, out)
	}
}

func TestReviewOnlyFixByHandHasNoMenu(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	linkIntoDotfiles(t, env, claudeMD(env), read(t, claudeMD(env)))
	before := testenv.TreeHash(t, env.Home)
	m := picking(nil)

	out, code := run(t, env, m, doctor.Options{})

	if code != 0 || len(m.asked) != 0 {
		t.Errorf("exit %d, asked %q, want 0 and no question:\n%s", code, m.asked, out)
	}
	if !strings.Contains(out, "Fix by hand") || !strings.HasSuffix(out, "\nNothing PromptStor can do here; fix these by hand.\n") {
		t.Errorf("output:\n%s", out)
	}
	if testenv.TreeHash(t, env.Home) != before {
		t.Error("the home changed")
	}
}

func TestReviewWithOnlyKnownLimitsHasNothingToDo(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	m := picking(nil)

	out, code := run(t, env, m, doctor.Options{})

	if code != 0 || len(m.asked) != 0 || !strings.HasSuffix(out, "\nNothing to do.\n") {
		t.Errorf("exit %d, asked %q:\n%s", code, m.asked, out)
	}
}

func TestReviewYesWritesWhatItWroteBefore(t *testing.T) {
	yes := func(env paths.Env) (string, int) {
		return run(t, env, doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true), doctor.Options{Yes: true})
	}
	held := driftedHome(t)
	before := testenv.TreeHash(t, held.Home)
	out, code := yes(held)
	if code != 1 || testenv.TreeHash(t, held.Home) != before {
		t.Errorf("--yes with a hand edit: exit %d, want 1 and nothing written:\n%s", code, out)
	}

	pending := fixtureHome(t)
	firstRun(t, pending)
	write(t, filepath.Join(pending.LibraryDir(), "rules", "plain-language.md"), "---\npromptstor:\n  id: ps_0000000000000000000000DR02\n---\nWrite in plain language.\n")
	out, code = yes(pending)
	if code != 0 || !strings.Contains(read(t, codexMD(pending)), "Write in plain language.") {
		t.Errorf("--yes with a new rule: exit %d:\n%s", code, out)
	}
}

func TestReviewCancelWritesNothing(t *testing.T) {
	answers := []answer{{handEdited, putBack}, {acknowledge, "yes"}}
	cases := map[string]struct {
		picks []string
		code  int
	}{
		"at once":        {picks: []string{cancel}, code: 1},
		"after deciding": {picks: []string{"Decide ", cancel}, code: 0},
		"after showing":  {picks: []string{showChanges, cancel}, code: 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env := driftedHome(t)
			before := testenv.TreeHash(t, env.Home)
			m := picking(answers, c.picks...)

			out, code := run(t, env, m, doctor.Options{})

			if code != c.code || len(m.picks) != 0 {
				t.Errorf("exit %d, want %d, unused picks %q:\n%s", code, c.code, m.picks, out)
			}
			if testenv.TreeHash(t, env.Home) != before {
				t.Error("the home changed")
			}
			if name == "after showing" && !strings.Contains(out, "+Write in plain language.") {
				t.Errorf("no diffs shown:\n%s", out)
			}
		})
	}
}

func TestReviewCancelledDecisionWritesNothing(t *testing.T) {
	env := driftedHome(t)
	before := testenv.TreeHash(t, env.Home)
	p := &cancelling{menus: picking(nil, "Decide ")}
	var out bytes.Buffer

	_, err := doctor.Run(newEngine(t, env), p, &out, doctor.Options{})

	if !errors.Is(err, doctor.ErrCancelled) {
		t.Fatalf("err = %v; want ErrCancelled", err)
	}
	if testenv.TreeHash(t, env.Home) != before {
		t.Error("the home changed")
	}
}

type cancelling struct{ *menus }

func (c *cancelling) Select(q string, opts []string, def int) (int, error) {
	if q == whatNow {
		return c.menus.Select(q, opts, def)
	}
	return 0, doctor.ErrCancelled
}

func TestDecideSkipsAnsweredDecisions(t *testing.T) {
	env := driftedHome(t)
	m := picking([]answer{{handEdited, decideLater}, {acknowledge, "yes"}}, "Decide ", cancel)

	out, _ := run(t, env, m, doctor.Options{})

	if m.asksOf(handEdited) != 1 || m.asksOf(acknowledge) != 2 {
		t.Errorf("asked %q", m.asked)
	}
	if optionStarting(m.shown[0], "Decide the 3 things") != 0 || optionStarting(m.shown[1], "Decide ") >= 0 {
		t.Errorf("menus %q", m.shown)
	}
	for _, row := range []string{"CLAUDE.md edited by hand in Claude Code  chosen: Decide later (this file is not synced until then)\n", "secrets: new deny, Codex needs your OK  chosen: OK given\n"} {
		if !strings.Contains(out, row) {
			t.Errorf("no row %q:\n%s", row, out)
		}
	}
}

func TestSyncCountComesFromThePlanAfterDecisions(t *testing.T) {
	env := driftedHome(t)
	m := picking([]answer{{handEdited, putBack}, {acknowledge, "yes"}}, "Decide ", "Sync ")

	out, code := run(t, env, m, doctor.Options{})

	label := m.shown[1][0]
	count, err := strconv.Atoi(strings.Fields(strings.TrimPrefix(label, "Sync "))[0])
	if err != nil || strings.Contains(label, "decide later") {
		t.Fatalf("menu %q", m.shown[1])
	}
	written := syncedCount(out)
	if code != 0 || count != written {
		t.Errorf("exit %d, offered %d files, wrote %d:\n%s", code, count, written, out)
	}
	if !strings.Contains(out, fmt.Sprintf("Sync     %d files out of date", count)) {
		t.Errorf("the SYNC row does not say %d:\n%s", count, out)
	}
	if strings.Contains(read(t, claudeMD(env)), "twice") {
		t.Error("the hand edit was not overwritten")
	}
}

func TestDecisionsWithNoFileToWriteCanBeSaved(t *testing.T) {
	env, _, _ := adoptedCopyBesideDotfiles(t)
	if _, err := os.Stat(env.KeptCopiesPath()); err == nil {
		t.Fatal("setup: a kept answer is already stored")
	}
	m := picking(nil, "Decide ", saveChoices)

	out, code := run(t, env, m, doctor.Options{})

	if _, err := os.Stat(env.KeptCopiesPath()); code != 0 || err != nil {
		t.Errorf("exit %d, kept answer: %v, menus %q:\n%s", code, err, m.shown, out)
	}
	if !strings.HasSuffix(out, "\nSaved your choices.\n") {
		t.Errorf("no closing line after saving:\n%s", out)
	}
}

func TestReviewDryRunShowsTheReportAndAsksNothing(t *testing.T) {
	env := driftedHome(t)
	before := testenv.TreeHash(t, env.Home)
	m := picking(nil)

	out, code := run(t, env, m, doctor.Options{DryRun: true})

	if code != 1 || len(m.asked) != 0 || !strings.HasSuffix(out, "\ndry run: nothing was written\n") {
		t.Errorf("exit %d, asked %q:\n%s", code, m.asked, out)
	}
	if testenv.TreeHash(t, env.Home) != before {
		t.Error("the home changed")
	}
}

func TestReviewWithAnUndecidedEditAndNothingElseSaysItIsLeft(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	editedClaude(t, env)
	before := testenv.TreeHash(t, env.Home)
	m := picking([]answer{{handEdited, decideLater}}, "Decide ")

	out, code := run(t, env, m, doctor.Options{})

	if code != 1 || !strings.HasSuffix(out, "\n1 hand edit is left as it is; nothing is synced until it is resolved.\n") {
		t.Errorf("exit %d, menus %q:\n%s", code, m.shown, out)
	}
	if testenv.TreeHash(t, env.Home) != before {
		t.Error("the home changed")
	}
}

func TestKeptHandEditIsCountedAndShownBeforeItIsStored(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	editedClaude(t, env)
	library := testenv.TreeHash(t, env.LibraryDir())
	pull := []answer{{handEdited, keepMyEdit}}

	preview, _ := run(t, env, picking(pull, "Decide ", showChanges, cancel), doctor.Options{})

	if testenv.TreeHash(t, env.LibraryDir()) != library {
		t.Fatal("the library was written before Sync")
	}
	if !strings.Contains(preview, "--- "+codexMD(env)) || !strings.Contains(preview, "+Run the full test suite twice") {
		t.Errorf("the preview misses the kept edit:\n%s", preview)
	}
	m := picking(pull, "Decide ", "Sync ")

	out, code := run(t, env, m, doctor.Options{})

	if written := syncedCount(out); code != 0 || written != 1 || m.shown[1][0] != "Sync 1 file" {
		t.Errorf("exit %d, menu %q, wrote %d:\n%s", code, m.shown[1], written, out)
	}
	if !strings.Contains(read(t, codexMD(env)), "twice") {
		t.Error("the kept edit did not reach Codex")
	}
}

func TestSyncStillWritesWhenTheOnlyAnswerIsARememberedNo(t *testing.T) {
	env, _, _ := adoptedCopyBesideDotfiles(t)
	write(t, filepath.Join(env.LibraryDir(), "rules", "plain-language.md"), "---\npromptstor:\n  id: ps_0000000000000000000000DR02\n---\nWrite in plain language.\n")
	m := picking(nil, "Decide ", "Sync ")

	out, code := run(t, env, m, doctor.Options{})

	if code != 0 || !strings.Contains(read(t, codexMD(env)), "Write in plain language.") {
		t.Errorf("exit %d, menus %q:\n%s", code, m.shown, out)
	}
	if _, err := os.Stat(env.KeptCopiesPath()); err != nil {
		t.Errorf("the answer was not kept: %v", err)
	}
}
