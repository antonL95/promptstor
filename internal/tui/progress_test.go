package tui

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
)

var _ doctor.Presenter = (*Prompter)(nil)

const (
	showCursor = "\x1b[?25h"
	hideCursor = "\x1b[?25l"
	spinTitle  = "Looking for coding agents"
)

type watched struct {
	mu    sync.Mutex
	out   bytes.Buffer
	text  string
	seen  chan struct{}
	found bool
}

func watchFor(text string) *watched { return &watched{text: text, seen: make(chan struct{})} }

func (w *watched) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.out.Write(p)
	if !w.found && strings.Contains(ansi.Strip(w.out.String()), w.text) {
		w.found = true
		close(w.seen)
	}
	return n, err
}

func (w *watched) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.out.String()
}

func (w *watched) drawn(t *testing.T) {
	t.Helper()
	select {
	case <-w.seen:
	case <-time.After(5 * time.Second):
		t.Errorf("the spinner never drew %q", w.text)
	}
}

func shownCursorLast(out string) bool {
	return strings.LastIndex(out, showCursor) > strings.LastIndex(out, hideCursor)
}

func TestProgressRunsAndSettles(t *testing.T) {
	p, out := prompter(t, nil)
	ran := false

	err := p.Progress(spinTitle, true, func() error {
		ran = true
		return nil
	})

	if err != nil || !ran {
		t.Fatalf("Progress = %v, ran %v", err, ran)
	}
	if !strings.HasSuffix(out.String(), "✓ "+spinTitle+"\n") {
		t.Errorf("output ends with %q", tail(out.String()))
	}
}

func TestProgressReturnsRunError(t *testing.T) {
	failed := errors.New("disk is full")
	for name, cancellable := range map[string]bool{"cancellable": true, "not cancellable": false} {
		t.Run(name, func(t *testing.T) {
			p, out := prompter(t, nil)

			err := p.Progress(spinTitle, cancellable, func() error { return failed })

			if !errors.Is(err, failed) {
				t.Fatalf("err = %v; want %v", err, failed)
			}
			if strings.Contains(out.String(), "✓") {
				t.Errorf("a failed step settled as done: %q", out.String())
			}
		})
	}
}

func TestProgressCancellableCtrlC(t *testing.T) {
	for name, press := range map[string]string{"ctrl c": ctrlC, "esc": esc} {
		t.Run(name, func(t *testing.T) {
			p, out := prompter(t, nil, press)
			release := make(chan struct{})
			defer close(release)

			err := p.Progress(spinTitle, true, func() error {
				<-release
				return nil
			})

			var signalled doctor.Signalled
			if !errors.Is(err, doctor.ErrCancelled) || errors.As(err, &signalled) {
				t.Fatalf("err = %v; want a plain cancel", err)
			}
			if !strings.HasSuffix(out.String(), "cancelled\n") || !shownCursorLast(out.String()) {
				t.Errorf("output ends with %q", tail(out.String()))
			}
		})
	}
}

func TestProgressNotCancellableIgnoresKeys(t *testing.T) {
	in := &signalled{reading: make(chan struct{}), done: make(chan struct{})}
	defer close(in.done)
	out := watchFor(spinTitle)
	p := New(in, out, &fakeTerm{}, env(nil))
	own := errors.New("the run's own result")
	finished := false

	err := p.Progress(spinTitle, false, func() error {
		out.drawn(t)
		finished = true
		return own
	})

	if !errors.Is(err, own) || errors.Is(err, doctor.ErrCancelled) || !finished {
		t.Fatalf("err = %v, finished %v; want the run's own result", err, finished)
	}
	select {
	case <-in.reading:
		t.Error("the input was read, so keys can reach the apply")
	default:
	}
	if !shownCursorLast(out.String()) {
		t.Errorf("the cursor stays hidden: %q", out.String())
	}
}

func TestProgressNotCancellableKeepsTheCursorWhileItRuns(t *testing.T) {
	out := watchFor(spinTitle)
	p := New(strings.NewReader(""), out, &fakeTerm{}, env(nil))
	var during string

	err := p.Progress(spinTitle, false, func() error {
		out.drawn(t)
		during = out.String()
		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
	if !shownCursorLast(during) {
		t.Errorf("a signal now would leave the cursor hidden: %q", during)
	}
}

func TestProgressAsksTheTerminalForNothing(t *testing.T) {
	for name, cancellable := range map[string]bool{"cancellable": true, "not cancellable": false} {
		t.Run(name, func(t *testing.T) {
			in := &signalled{reading: make(chan struct{}), done: make(chan struct{})}
			defer close(in.done)
			out := watchFor(spinTitle)
			p := New(in, out, &fakeTerm{}, env(map[string]string{"TERM": "xterm-ghostty"}))

			err := p.Progress(spinTitle, cancellable, func() error {
				out.drawn(t)
				return nil
			})

			if err != nil {
				t.Fatal(err)
			}
			for what, sequence := range map[string]string{
				"the synchronized output query": ansi.RequestModeSynchronizedOutput,
				"the unicode core query":        ansi.RequestModeUnicodeCore,
				"the keyboard query":            ansi.RequestKittyKeyboard,
				"disambiguated keys":            ansi.KittyKeyboard(ansi.KittyDisambiguateEscapeCodes, 1),
				"other keys as escapes":         ansi.SetModifyOtherKeys2,
			} {
				if strings.Contains(out.String(), sequence) {
					t.Errorf("the spinner sent %s: %q", what, out.String())
				}
			}
		})
	}
}

func TestProgressPanicRestoresAndRepanics(t *testing.T) {
	for name, cancellable := range map[string]bool{"cancellable": true, "not cancellable": false} {
		t.Run(name, func(t *testing.T) {
			p, out := prompter(t, nil)
			var recovered any

			func() {
				defer func() { recovered = recover() }()
				_ = p.Progress(spinTitle, cancellable, func() error { panic("boom") })
			}()

			if recovered != "boom" {
				t.Fatalf("recovered %v; want boom", recovered)
			}
			if !shownCursorLast(out.String()) {
				t.Errorf("the cursor stays hidden: %q", out.String())
			}
		})
	}
}

func TestSignalDuringACancellableProgressCancelsAndNamesTheSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			if signal.Ignored(sig) {
				t.Skip("the signal is ignored here")
			}
			self, err := os.FindProcess(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			for range signalRounds {
				p := New(strings.NewReader(""), io.Discard, &fakeTerm{}, env(nil))
				release := make(chan struct{})

				err := p.Progress(spinTitle, true, func() error {
					if err := self.Signal(sig); err != nil {
						return err
					}
					<-release
					return nil
				})
				close(release)

				var got doctor.Signalled
				carried := errors.As(err, &got)
				if !errors.Is(err, doctor.ErrCancelled) || carried != (sig != syscall.SIGINT) || (carried && got.Signal != sig) {
					t.Fatalf("err = %v for %v", err, sig)
				}
			}
		})
	}
}

const interruptedChild = "PROMPTSTOR_TEST_INTERRUPTED_PROGRESS"

func TestSignalDuringANotCancellableProgressKillsTheProcess(t *testing.T) {
	if os.Getenv(interruptedChild) != "" {
		p := New(strings.NewReader(""), io.Discard, &fakeTerm{}, env(nil))
		_ = p.Progress(spinTitle, false, func() error {
			self, err := os.FindProcess(os.Getpid())
			if err != nil {
				return err
			}
			if err := self.Signal(syscall.SIGTERM); err != nil {
				return err
			}
			time.Sleep(5 * time.Second)
			return nil
		})
		return
	}
	if signal.Ignored(syscall.SIGTERM) {
		t.Skip("the signal is ignored here")
	}
	child := exec.Command(os.Args[0], "-test.run=^TestSignalDuringANotCancellableProgressKillsTheProcess$")
	child.Env = append(os.Environ(), interruptedChild+"=1")

	err := child.Run()

	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("the child ended with %v, want death by %v", err, syscall.SIGTERM)
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && (!status.Signaled() || status.Signal() != syscall.SIGTERM) {
		t.Errorf("the child ended with %v, want death by %v", err, syscall.SIGTERM)
	}
}

func TestIntroNamesTheAppAndCountsAgents(t *testing.T) {
	cases := []struct {
		agents []string
		want   string
	}{
		{[]string{"Claude Code", "Codex", "Gemini CLI"}, " PromptStor  first run · 3 agents found\n\n"},
		{[]string{"Codex"}, " PromptStor  first run · 1 agent found\n\n"},
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			p, out := prompter(t, nil)

			p.Intro(c.agents)

			if out.String() != c.want {
				t.Errorf("Intro printed %q; want %q", out.String(), c.want)
			}
		})
	}
}
