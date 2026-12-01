package doctor_test

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/paths"
)

func newDeny(t *testing.T, env paths.Env) {
	t.Helper()
	write(t, filepath.Join(env.LibraryDir(), "permissions", "secrets.yaml"), "promptstor:\n  id: ps_0000000000000000000000DR01\ndeny_paths:\n  - ~/.ssh/**\n")
}

func deniedHome(t *testing.T) paths.Env {
	t.Helper()
	env := fixtureHome(t)
	firstRun(t, env)
	newDeny(t, env)
	run(t, env, yesPrompter(), doctor.Options{Yes: true})
	return env
}

func TestExitCodeSaysWhetherCheckWouldBeClean(t *testing.T) {
	inSync := func(t *testing.T) paths.Env {
		env := fixtureHome(t)
		firstRun(t, env)
		return env
	}
	onlyFixByHand := func(t *testing.T) paths.Env {
		env := inSync(t)
		linkIntoDotfiles(t, env, claudeMD(env), read(t, claudeMD(env)))
		return env
	}
	picks := func(p ...string) func() doctor.Prompter {
		return func() doctor.Prompter { return picking(nil, p...) }
	}
	cases := map[string]struct {
		home     func(*testing.T) paths.Env
		prompter func() doctor.Prompter
		opt      doctor.Options
		code     int
	}{
		"nothing to do":                {home: inSync, prompter: picks(), code: 0},
		"only fix by hand":             {home: onlyFixByHand, prompter: picks(), code: 1},
		"only fix by hand dry run":     {home: onlyFixByHand, prompter: picks(), opt: doctor.Options{DryRun: true}, code: 1},
		"only fix by hand with yes":    {home: onlyFixByHand, prompter: yesPrompter, opt: doctor.Options{Yes: true}, code: 1},
		"dry run with drift":           {home: pendingHome, prompter: picks(), opt: doctor.Options{DryRun: true}, code: 1},
		"dry run with yes and drift":   {home: pendingHome, prompter: yesPrompter, opt: doctor.Options{Yes: true, DryRun: true}, code: 1},
		"cancel with drift":            {home: pendingHome, prompter: picks(cancel), code: 1},
		"declined ack with yes":        {home: deniedHome, prompter: yesPrompter, opt: doctor.Options{Yes: true}, code: 1},
		"declined ack then cancel":     {home: deniedHome, prompter: func() doctor.Prompter { return picking([]answer{{acknowledge, "no"}}, "Decide ") }, code: 1},
		"sync that leaves all clean":   {home: pendingHome, prompter: picks("Sync "), code: 0},
		"yes that leaves all clean":    {home: pendingHome, prompter: yesPrompter, opt: doctor.Options{Yes: true}, code: 0},
		"sync with an undecided edit":  {home: driftedHome, prompter: picks("Sync the "), code: 1},
		"sync beside a fix by hand":    {home: fixByHandWithPending, prompter: picks("Sync "), code: 1},
		"unresolved hand edit and yes": {home: driftedHome, prompter: yesPrompter, opt: doctor.Options{Yes: true}, code: 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env := c.home(t)

			out, code := run(t, env, c.prompter(), c.opt)

			if code != c.code {
				t.Errorf("exit %d, want %d:\n%s", code, c.code, out)
			}
			check, checked := run(t, env, &script{}, doctor.Options{Check: true, DryRun: true})
			if checked != c.code {
				t.Errorf("doctor --check right after exits %d, want %d:\n%s", checked, c.code, check)
			}
		})
	}
}

func fixByHandWithPending(t *testing.T) paths.Env {
	t.Helper()
	env := fixByHandHome(t)
	write(t, filepath.Join(env.LibraryDir(), "rules", "plain-language.md"), "---\npromptstor:\n  id: ps_0000000000000000000000DR02\n---\nWrite in plain language.\n")
	return env
}

type breakingOnSave struct {
	*menus
	broken func()
}

func (b *breakingOnSave) Select(q string, opts []string, def int) (int, error) {
	at, err := b.menus.Select(q, opts, def)
	if err == nil && q == whatNow && opts[at] == saveChoices {
		b.broken()
	}
	return at, err
}

func TestAFailedCheckAfterSavingExitsOne(t *testing.T) {
	env, _, _ := adoptedCopyBesideDotfiles(t)
	p := &breakingOnSave{menus: picking(nil, "Decide ", saveChoices), broken: func() {
		write(t, filepath.Join(env.LibraryDir(), "rules", "broken.md"), "---\npromptstor: [\n---\n")
	}}
	var out bytes.Buffer

	code, err := doctor.Run(newEngine(t, env), p, &out, doctor.Options{})

	if err != nil || code != 1 {
		t.Fatalf("exit %d, err %v:\n%s", code, err, out.String())
	}
	if !strings.Contains(out.String(), "Saved your choices.\n") || !strings.Contains(out.String(), "could not check the result: ") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestJSONReviewExitCodeSaysWhetherCheckWouldBeClean(t *testing.T) {
	inSync := func(t *testing.T) paths.Env {
		env := fixtureHome(t)
		firstRun(t, env)
		return env
	}
	for name, c := range map[string]struct {
		home func(*testing.T) paths.Env
		opt  doctor.Options
		code int
	}{
		"nothing to do":              {home: inSync, opt: doctor.Options{JSON: true, Yes: true}, code: 0},
		"dry run with drift":         {home: pendingHome, opt: doctor.Options{JSON: true, DryRun: true}, code: 1},
		"drift without yes":          {home: pendingHome, opt: doctor.Options{JSON: true}, code: 1},
		"declined ack":               {home: deniedHome, opt: doctor.Options{JSON: true, Yes: true}, code: 1},
		"unresolved edit":            {home: driftedHome, opt: doctor.Options{JSON: true, Yes: true}, code: 1},
		"sync that leaves all clean": {home: pendingHome, opt: doctor.Options{JSON: true, Yes: true}, code: 0},
		"sync beside a fix by hand":  {home: fixByHandWithPending, opt: doctor.Options{JSON: true, Yes: true}, code: 1},
	} {
		t.Run(name, func(t *testing.T) {
			env := c.home(t)

			out, code := run(t, env, yesPrompter(), c.opt)

			if code != c.code {
				t.Errorf("exit %d, want %d:\n%s", code, c.code, out)
			}
			check, checked := run(t, env, &script{}, doctor.Options{Check: true, DryRun: true})
			if checked != c.code {
				t.Errorf("doctor --check right after exits %d, want %d:\n%s", checked, c.code, check)
			}
		})
	}
}

func TestAFailedCheckAfterAJSONSyncExitsOne(t *testing.T) {
	env := pendingHome(t)
	e := newEngine(t, env)
	e.Now = onceSnapshotted(t, env, e.Now, func() {
		write(t, filepath.Join(env.LibraryDir(), "rules", "broken.md"), "---\npromptstor: [\n---\n")
	})
	var out, messages bytes.Buffer

	code, err := doctor.Run(e, yesPrompter(), &out, doctor.Options{JSON: true, Yes: true, Stderr: &messages})

	if err != nil || code != 1 {
		t.Fatalf("exit %d, err %v:\n%s%s", code, err, out.String(), messages.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Errorf("stdout is not one JSON document: %v\n%s", err, out.String())
	}
	if !strings.Contains(messages.String(), "could not check the result: ") {
		t.Errorf("messages:\n%s", messages.String())
	}
}
