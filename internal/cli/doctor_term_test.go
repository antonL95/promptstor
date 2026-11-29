package cli

import (
	"errors"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/testenv"
	"github.com/antonL95/promptstor/internal/tui"
)

type quietTerminal struct{}

func (quietTerminal) Size() (int, int, error) { return 80, 24, nil }

func (quietTerminal) DiscardInput() error { return nil }

func terminalDeps(t *testing.T, keys string) Deps {
	t.Helper()
	d := firstRunHome(t)
	d.Stdin = strings.NewReader(keys)
	d.TTY = true
	d.OutTTY = true
	d.Term = quietTerminal{}
	return d
}

func usesTui(d Deps, opt doctor.Options) bool {
	_, ok := d.prompter(d.Stdin, io.Discard, opt).(*tui.Prompter)
	return ok
}

func termIs(value string) func(*Deps) {
	return func(d *Deps) {
		d.Env.Getenv = func(name string) string {
			if name == "TERM" {
				return value
			}
			return ""
		}
	}
}

func TestInteractiveDoctorUsesTui(t *testing.T) {
	for name, change := range map[string]func(*Deps){
		"no TERM":  func(*Deps) {},
		"an xterm": termIs("xterm-256color"),
	} {
		t.Run(name, func(t *testing.T) {
			d := terminalDeps(t, "")
			change(&d)

			if !usesTui(d, doctor.Options{}) {
				t.Error("an interactive doctor does not use the tui")
			}
		})
	}
}

func TestDoctorUsesLinePrompterOutsideAnInteractiveTerminal(t *testing.T) {
	cases := map[string]struct {
		change func(*Deps)
		opt    doctor.Options
		args   []string
	}{
		"piped stdin":   {change: func(d *Deps) { d.TTY = false }},
		"piped stdout":  {change: func(d *Deps) { d.OutTTY = false }},
		"dumb terminal": {change: termIs("dumb")},
		"no terminal":   {change: func(d *Deps) { d.Term = nil }},
		"yes":           {opt: doctor.Options{Yes: true}, args: []string{"--yes"}},
		"json":          {opt: doctor.Options{JSON: true}, args: []string{"--json"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d := terminalDeps(t, "")
			if tc.change != nil {
				tc.change(&d)
			}

			if usesTui(d, tc.opt) {
				t.Fatal("the tui was chosen, it would wait forever at end of input")
			}
			out, _ := run(t, d, append([]string{"doctor", "--dry-run"}, tc.args...)...)

			if strings.Contains(out, "\x1b") {
				t.Errorf("escape sequences in output: %q", out)
			}
		})
	}
}

func TestDoctorUsesLinePrompterWhenStdoutIsPiped(t *testing.T) {
	d := terminalDeps(t, "")
	d.OutTTY = false

	out, err := run(t, d, "doctor", "--dry-run")

	if !strings.Contains(out, "  1) ") || !strings.Contains(out, "choose [") {
		t.Errorf("no line prompt (%v):\n%s", err, out)
	}
}

type waitingInput struct {
	reading chan struct{}
	once    sync.Once
	done    chan struct{}
}

func (r *waitingInput) Read([]byte) (int, error) {
	r.once.Do(func() { close(r.reading) })
	<-r.done
	return 0, io.EOF
}

func TestDoctorKilledAtAPromptReportsTheSignalAndWritesNothing(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			if signal.Ignored(sig) {
				t.Skip("the signal is ignored here")
			}
			in := &waitingInput{reading: make(chan struct{}), done: make(chan struct{})}
			t.Cleanup(func() { close(in.done) })
			d := terminalDeps(t, "")
			d.Stdin = in
			var stderr strings.Builder
			d.Stderr = &stderr
			before := testenv.TreeHash(t, d.Env.Home)
			finished := make(chan error, 1)

			go func() {
				_, err := run(t, d, "doctor")
				finished <- err
			}()
			<-in.reading
			self, err := os.FindProcess(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			if err := self.Signal(sig); err != nil {
				t.Fatal(err)
			}

			select {
			case err = <-finished:
			case <-time.After(10 * time.Second):
				t.Fatal("doctor did not end on the signal")
			}
			var got doctor.Signalled
			if !errors.As(err, &got) || got.Signal != sig {
				t.Fatalf("error %v, want it to carry %v", err, sig)
			}
			if stderr.Len() != 0 {
				t.Errorf("stderr: %s", stderr.String())
			}
			if testenv.TreeHash(t, d.Env.Home) != before {
				t.Error("a killed doctor wrote to the home")
			}
		})
	}
}

func TestDoctorCtrlCExits130AndWritesNothing(t *testing.T) {
	for name, keys := range map[string]string{"ctrl c": "\x03", "esc": "\x1b"} {
		t.Run(name, func(t *testing.T) {
			d := terminalDeps(t, keys)
			var stderr strings.Builder
			d.Stderr = &stderr
			before := testenv.TreeHash(t, d.Env.Home)

			out, err := run(t, d, "doctor")

			var code ExitCode
			if !errors.As(err, &code) || code != 130 {
				t.Fatalf("error %v, want exit 130\n%s", err, out)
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
