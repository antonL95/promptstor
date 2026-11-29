package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/testenv"
)

type recordingTerminal struct {
	raws     int
	restores int
}

func (t *recordingTerminal) MakeRaw() (func() error, error) {
	t.raws++
	return func() error {
		t.restores++
		return nil
	}, nil
}

func (t *recordingTerminal) Size() (int, int, error) { return 80, 24, nil }

func (t *recordingTerminal) DiscardInput() error { return nil }

func terminalDeps(t *testing.T, keys string) (Deps, *recordingTerminal) {
	t.Helper()
	d := firstRunHome(t)
	term := &recordingTerminal{}
	d.Stdin = strings.NewReader(keys)
	d.TTY = true
	d.OutTTY = true
	d.Term = term
	return d, term
}

func TestDoctorUsesLinePrompterWhenStdoutIsPiped(t *testing.T) {
	d, term := terminalDeps(t, "")
	d.OutTTY = false

	out, err := run(t, d, "doctor", "--dry-run")

	if term.raws != 0 {
		t.Errorf("raw mode entered %d times with piped stdout", term.raws)
	}
	if !strings.Contains(out, "  1) ") || !strings.Contains(out, "choose [") {
		t.Errorf("no line prompt (%v):\n%s", err, out)
	}
	if strings.Contains(out, "\x1b") {
		t.Errorf("escape sequences in piped output: %q", out)
	}
}

func TestDoctorUsesLinePrompterOutsideAnInteractiveTerminal(t *testing.T) {
	cases := map[string]struct {
		change func(*Deps)
		args   []string
	}{
		"piped stdin": {change: func(d *Deps) { d.TTY = false }},
		"dumb terminal": {change: func(d *Deps) {
			d.Env.Getenv = func(name string) string {
				if name == "TERM" {
					return "dumb"
				}
				return ""
			}
		}},
		"no terminal": {change: func(d *Deps) { d.Term = nil }},
		"yes":         {args: []string{"--yes"}},
		"json":        {args: []string{"--json"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d, term := terminalDeps(t, "")
			if tc.change != nil {
				tc.change(&d)
			}

			out, _ := run(t, d, append([]string{"doctor", "--dry-run"}, tc.args...)...)

			if term.raws != 0 {
				t.Errorf("raw mode entered %d times:\n%s", term.raws, out)
			}
			if strings.Contains(out, "\x1b") {
				t.Errorf("escape sequences in output: %q", out)
			}
		})
	}
}

func TestDoctorCtrlCExits130AndWritesNothing(t *testing.T) {
	for name, keys := range map[string]string{"ctrl c": "\x03", "esc": "\x1b"} {
		t.Run(name, func(t *testing.T) {
			d, term := terminalDeps(t, keys)
			var stderr strings.Builder
			d.Stderr = &stderr
			before := testenv.TreeHash(t, d.Env.Home)

			out, err := run(t, d, "doctor")

			var code ExitCode
			if !errors.As(err, &code) || code != 130 {
				t.Fatalf("error %v, want exit 130\n%s", err, out)
			}
			if term.raws != 1 || term.restores != 1 {
				t.Errorf("raw %d, restored %d, want 1 and 1", term.raws, term.restores)
			}
			if !strings.Contains(out, "cancelled") || stderr.Len() != 0 {
				t.Errorf("output:\n%s\nstderr: %s", out, stderr.String())
			}
			if testenv.TreeHash(t, d.Env.Home) != before {
				t.Error("a cancelled doctor wrote to the home")
			}
		})
	}
}
