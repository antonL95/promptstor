package doctor_test

import (
	"bytes"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antonL95/promptstor/internal/backup"
	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/testenv"
)

const (
	readyQuestion = "Sync these files?"
	syncIt        = "Sync"
	showDiffs     = "Show the diffs"
	inSyncAgain   = "Every agent matches the library again."
)

var undoLine = regexp.MustCompile(`\n  UNDO  promptstor restore \S+\n`)

func pendingHome(t *testing.T) paths.Env {
	t.Helper()
	env := fixtureHome(t)
	firstRun(t, env)
	write(t, filepath.Join(env.LibraryDir(), "rules", "plain-language.md"), "---\npromptstor:\n  id: ps_0000000000000000000000DR02\n---\nWrite in plain language.\n")
	return env
}

func yesPrompter() doctor.Prompter {
	return doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true)
}

func TestReadyComesBeforeAnythingIsWritten(t *testing.T) {
	env := pendingHome(t)
	before := testenv.TreeHash(t, env.Home)
	m := picking(nil, "Sync ", cancel)
	m.ready = []string{cancel}

	out, code := run(t, env, m, doctor.Options{})

	if code != 1 || testenv.TreeHash(t, env.Home) != before {
		t.Errorf("exit %d, want 1 and nothing written:\n%s", code, out)
	}
	if len(m.readyShown) != 1 || !slices.Equal(m.readyShown[0], []string{syncIt, showDiffs, cancel}) {
		t.Errorf("ready menus %q", m.readyShown)
	}
	if len(m.shown) != 2 {
		t.Errorf("Cancel did not return to the drift menu: %q", m.shown)
	}
	if !regexp.MustCompile(`Ready to sync 3 files · backed up first · undo with one command\n  Claude Code +~/\.claude/CLAUDE\.md +1 rule added\n`).MatchString(out) {
		t.Errorf("no ready table:\n%s", out)
	}
	if strings.Contains(out, "+Write in plain language.") {
		t.Errorf("diffs shown unasked:\n%s", out)
	}
}

func TestShowTheDiffsReturnsToReady(t *testing.T) {
	env := pendingHome(t)
	before := testenv.TreeHash(t, env.Home)
	m := picking(nil, "Sync ", cancel)
	m.ready = []string{showDiffs, cancel}

	out, _ := run(t, env, m, doctor.Options{})

	if len(m.readyShown) != 2 || !strings.Contains(out, "+Write in plain language.") {
		t.Errorf("ready menus %q:\n%s", m.readyShown, out)
	}
	if testenv.TreeHash(t, env.Home) != before {
		t.Error("the home changed")
	}
}

func TestCancelOnReadyKeepsTheAnswers(t *testing.T) {
	env := driftedHome(t)
	before := testenv.TreeHash(t, env.Home)
	m := picking([]answer{{handEdited, putBack}, {acknowledge, "yes"}}, "Decide ", "Sync ", "Sync ")
	m.ready = []string{cancel, syncIt}

	out, code := run(t, env, m, doctor.Options{})

	if code != 0 || m.asksOf(handEdited) != 1 || testenv.TreeHash(t, env.Home) == before {
		t.Errorf("exit %d, asked %q:\n%s", code, m.asked, out)
	}
	if len(m.picks) != 0 || len(m.ready) != 0 || len(m.readyShown) != 2 {
		t.Errorf("unused picks %q, unused ready picks %q, ready menus %q", m.picks, m.ready, m.readyShown)
	}
	if strings.Contains(read(t, claudeMD(env)), "twice") {
		t.Error("the answer was lost after Cancel")
	}
}

func TestSyncedSaysInSyncOnlyWhenClean(t *testing.T) {
	cases := map[string]struct {
		home     func(*testing.T) paths.Env
		prompter func() doctor.Prompter
		yes      bool
		clean    bool
		tail     string
	}{
		"clean":          {home: pendingHome, prompter: func() doctor.Prompter { return picking(nil, "Sync ") }, clean: true},
		"clean with yes": {home: pendingHome, prompter: yesPrompter, yes: true, clean: true},
		"edit still held": {
			home:     driftedHome,
			prompter: func() doctor.Prompter { return picking(nil, "Sync the ") },
			tail:     "\n1 hand edit still waits for you; its file was not synced.\n",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env := c.home(t)

			out, _ := run(t, env, c.prompter(), doctor.Options{Yes: c.yes})

			headline := regexp.MustCompile(`\n✓ Synced [23] files\.`).FindString(out)
			if headline == "" || !undoLine.MatchString(out) {
				t.Fatalf("no done lines:\n%s", out)
			}
			if got := strings.Contains(out, headline+" "+inSyncAgain+"\n"); got != c.clean {
				t.Errorf("claim shown %v, want %v:\n%s", got, c.clean, out)
			}
			if !c.clean && strings.Contains(out, inSyncAgain) {
				t.Errorf("claimed in sync:\n%s", out)
			}
			if strings.Contains(out, "\nwrote ") || strings.Contains(out, "\nsnapshot ") {
				t.Errorf("raw sync lines remain:\n%s", out)
			}
			if !strings.HasSuffix(out, c.tail) {
				t.Errorf("want the closing line %q:\n%s", c.tail, out)
			}
			if c.yes && !strings.Contains(out, "Ready to sync 3 files · ") {
				t.Errorf("--yes shows no ready table:\n%s", out)
			}
		})
	}
}

func TestTheUndoLineNamesTheSnapshotThatWasTaken(t *testing.T) {
	env := pendingHome(t)

	out, _ := run(t, env, picking(nil, "Sync "), doctor.Options{})

	found := regexp.MustCompile(`\n  UNDO  promptstor restore (\S+)\n`).FindStringSubmatch(out)
	if found == nil {
		t.Fatalf("no undo line:\n%s", out)
	}
	snapshots, err := backup.Store{Env: env}.List()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(snapshots, func(s backup.Snapshot) bool { return s.ID == found[1] }) {
		t.Errorf("no snapshot %s in %+v", found[1], snapshots)
	}
}

func TestAFailedCheckAfterSyncingExitsOneWithoutAnError(t *testing.T) {
	env := pendingHome(t)
	e := newEngine(t, env)
	e.Now = onceSnapshotted(t, env, e.Now, func() {
		write(t, filepath.Join(env.LibraryDir(), "rules", "broken.md"), "---\npromptstor: [\n---\n")
	})
	var out bytes.Buffer

	code, err := doctor.Run(e, picking(nil, "Sync "), &out, doctor.Options{})

	if err != nil || code != 1 {
		t.Fatalf("exit %d, err %v:\n%s", code, err, out.String())
	}
	printed := out.String()
	if !strings.Contains(printed, "✓ Synced 3 files.\n") || !strings.Contains(printed, "\n  could not check the result: ") || strings.Contains(printed, inSyncAgain) {
		t.Errorf("output:\n%s", printed)
	}
	_, note, _ := strings.Cut(printed, "could not check the result: ")
	if !strings.Contains(note, " ~/.config/promptstor/library/rules/broken.md: ") || strings.Contains(note, env.Home) {
		t.Errorf("the note shows the full home path:\n%s", note)
	}
}

func TestYesWithNothingToWriteClosesLikeTheMenuDoes(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	write(t, filepath.Join(env.LibraryDir(), "permissions", "secrets.yaml"), "promptstor:\n  id: ps_0000000000000000000000DR01\ndeny_paths:\n  - ~/.ssh/**\n")
	run(t, env, yesPrompter(), doctor.Options{Yes: true})
	before := testenv.TreeHash(t, env.Home)

	out, code := run(t, env, yesPrompter(), doctor.Options{Yes: true})

	if code != 1 || !strings.HasSuffix(out, "\nNothing synced. 1 deny still needs your OK.\n") || strings.Contains(out, "✓") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if testenv.TreeHash(t, env.Home) != before {
		t.Error("the home changed")
	}
}

func onceSnapshotted(t *testing.T, env paths.Env, clock func() time.Time, act func()) func() time.Time {
	t.Helper()
	store := backup.Store{Env: env}
	taken := func() int {
		snapshots, err := store.List()
		if err != nil {
			t.Fatal(err)
		}
		return len(snapshots)
	}
	earlier, acted := taken(), false
	return func() time.Time {
		if !acted && taken() > earlier {
			acted = true
			act()
		}
		return clock()
	}
}

func TestSyncLines(t *testing.T) {
	env := driftedHome(t)
	m := picking([]answer{{handEdited, putBack}, {acknowledge, "yes"}}, "Decide ", "Sync ")

	out, _ := run(t, env, m, doctor.Options{})

	from := strings.Index(out, "\nReady to sync ")
	if from < 0 {
		t.Fatalf("no ready table:\n%s", out)
	}
	lines := regexp.MustCompile(`restore \S+`).ReplaceAll(withoutHome(env, out[from:]), []byte("restore SNAPSHOT"))
	testenv.Golden(t, filepath.Join("testdata", "golden", "sync-lines.txt"), lines)
}

func TestDeclinedAckWithNothingElseSaysWhatStillNeedsYou(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	write(t, filepath.Join(env.LibraryDir(), "permissions", "secrets.yaml"), "promptstor:\n  id: ps_0000000000000000000000DR01\ndeny_paths:\n  - ~/.ssh/**\n")
	run(t, env, picking(nil, "Decide ", "Sync "), doctor.Options{})
	before := testenv.TreeHash(t, env.Home)
	m := picking([]answer{{acknowledge, "no"}}, "Decide ")

	out, code := run(t, env, m, doctor.Options{})

	if code != 1 || !strings.HasSuffix(out, "\nNothing synced. 1 deny still needs your OK.\n") || strings.Contains(out, "Nothing to do.") {
		t.Errorf("exit %d, menus %q:\n%s", code, m.shown, out)
	}
	if testenv.TreeHash(t, env.Home) != before {
		t.Error("the home changed")
	}
}

func TestFailedSyncStillNamesTheSnapshot(t *testing.T) {
	env := pendingHome(t)
	e := newEngine(t, env)
	e.Now = onceSnapshotted(t, env, e.Now, func() { write(t, codexMD(env), "changed meanwhile\n") })
	var out bytes.Buffer

	_, err := doctor.Run(e, picking(nil, "Sync "), &out, doctor.Options{})

	if err == nil || !strings.Contains(err.Error(), "undo what was written with: promptstor restore ") {
		t.Fatalf("err = %v:\n%s", err, out.String())
	}
}
