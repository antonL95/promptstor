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

	"github.com/charmbracelet/x/ansi"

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

type screenOutput struct {
	mu       sync.Mutex
	out      strings.Builder
	prompted chan struct{}
	once     sync.Once
}

func (s *screenOutput) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.out.Write(p)
	if strings.Contains(ansi.Strip(s.out.String()), "choose") {
		s.once.Do(func() { close(s.prompted) })
	}
	return n, err
}

func (s *screenOutput) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.String()
}

type atPrompt struct {
	d        Deps
	typing   *os.File
	screen   *screenOutput
	finished chan error
}

func doctorAtItsFirstPrompt(t *testing.T) *atPrompt {
	t.Helper()
	in, typing, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = typing.Close()
		_ = in.Close()
	})
	a := &atPrompt{d: terminalDeps(t, ""), typing: typing, screen: &screenOutput{prompted: make(chan struct{})}, finished: make(chan error, 1)}
	a.d.Stdin = in
	a.d.Stdout = a.screen
	return a
}

func (a *atPrompt) start(t *testing.T) {
	t.Helper()
	cmd := NewRoot(a.d)
	cmd.SetArgs([]string{"doctor"})
	go func() { a.finished <- cmd.Execute() }()
	select {
	case <-a.screen.prompted:
	case err := <-a.finished:
		t.Fatalf("doctor ended before its first prompt: %v\n%s", err, a.screen.String())
	case <-time.After(10 * time.Second):
		t.Fatalf("doctor never asked:\n%s", a.screen.String())
	}
}

func (a *atPrompt) end(t *testing.T) error {
	t.Helper()
	select {
	case err := <-a.finished:
		return err
	case <-time.After(10 * time.Second):
		t.Fatalf("doctor did not end:\n%s", a.screen.String())
		return nil
	}
}

func TestDoctorKilledAtAPromptReportsTheSignalAndWritesNothing(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			if signal.Ignored(sig) {
				t.Skip("the signal is ignored here")
			}
			a := doctorAtItsFirstPrompt(t)
			var stderr strings.Builder
			a.d.Stderr = &stderr
			before := testenv.TreeHash(t, a.d.Env.Home)

			a.start(t)
			self, err := os.FindProcess(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			if err := self.Signal(sig); err != nil {
				t.Fatal(err)
			}
			err = a.end(t)

			var got doctor.Signalled
			if !errors.As(err, &got) || got.Signal != sig {
				t.Fatalf("error %v, want it to carry %v", err, sig)
			}
			if stderr.Len() != 0 {
				t.Errorf("stderr: %s", stderr.String())
			}
			if testenv.TreeHash(t, a.d.Env.Home) != before {
				t.Error("a killed doctor wrote to the home")
			}
		})
	}
}

func TestDoctorCtrlCExits130AndWritesNothing(t *testing.T) {
	for name, keys := range map[string]string{"ctrl c": "\x03", "esc": "\x1b"} {
		t.Run(name, func(t *testing.T) {
			a := doctorAtItsFirstPrompt(t)
			var stderr strings.Builder
			a.d.Stderr = &stderr
			before := testenv.TreeHash(t, a.d.Env.Home)

			a.start(t)
			if _, err := a.typing.WriteString(keys); err != nil {
				t.Fatal(err)
			}
			err := a.end(t)
			out := a.screen.String()

			var code ExitCode
			if !errors.As(err, &code) || code != 130 {
				t.Fatalf("error %v, want exit 130\n%s", err, out)
			}
			if !strings.Contains(out, "cancelled") || stderr.Len() != 0 {
				t.Errorf("output:\n%s\nstderr: %s", out, stderr.String())
			}
			if testenv.TreeHash(t, a.d.Env.Home) != before {
				t.Error("a cancelled doctor wrote to the home")
			}
		})
	}
}
