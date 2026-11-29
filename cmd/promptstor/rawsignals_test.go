package main

import (
	"errors"
	"os"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"
)

type signalLog struct {
	mu         sync.Mutex
	events     []string
	raised     chan os.Signal
	restoreErr error
}

func newSignalLog() *signalLog { return &signalLog{raised: make(chan os.Signal, 4)} }

func (l *signalLog) record(event string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
}

func (l *signalLog) seen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events)
}

func (l *signalLog) restore() error {
	l.record("restore")
	return l.restoreErr
}

func (l *signalLog) detach() { l.record("detach") }

func (l *signalLog) raise(sig os.Signal) {
	l.record("raise " + sig.String())
	l.raised <- sig
}

func (l *signalLog) waitForRaise(t *testing.T) {
	t.Helper()
	select {
	case <-l.raised:
	case <-time.After(5 * time.Second):
		t.Fatal("the signal was not raised again")
	}
}

func TestSignalDuringPromptRestoresThenRaisesAgain(t *testing.T) {
	log := newSignalLog()
	signals := make(chan os.Signal, 1)
	stop := restoreOnSignal(signals, log.detach, log.restore, log.raise)

	signals <- syscall.SIGTERM
	log.waitForRaise(t)

	want := []string{"restore", "raise " + syscall.SIGTERM.String()}
	if !slices.Equal(log.seen(), want) {
		t.Fatalf("events %v, want %v", log.seen(), want)
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if want = append(want, "detach"); !slices.Equal(log.seen(), want) {
		t.Errorf("events after stop %v, want %v", log.seen(), want)
	}
}

func TestStopRestoresOnceAndRaisesNothing(t *testing.T) {
	log := newSignalLog()
	log.restoreErr = errors.New("not a tty")
	stop := restoreOnSignal(make(chan os.Signal, 1), log.detach, log.restore, log.raise)

	err := stop()

	if !errors.Is(err, log.restoreErr) {
		t.Errorf("stop returned %v", err)
	}
	if want := []string{"restore", "detach"}; !slices.Equal(log.seen(), want) {
		t.Errorf("events %v, want %v", log.seen(), want)
	}
}

func TestSignalArrivingAsThePromptEndsIsNotSwallowed(t *testing.T) {
	for range 100 {
		log := newSignalLog()
		signals := make(chan os.Signal, 1)
		signals <- syscall.SIGHUP
		stop := restoreOnSignal(signals, log.detach, log.restore, log.raise)

		if err := stop(); err != nil {
			t.Fatal(err)
		}

		if len(log.raised) != 1 {
			t.Fatalf("signal raised %d times, events %v", len(log.raised), log.seen())
		}
		events := log.seen()
		if restores := slices.Index(events, "restore"); restores < 0 || slices.Contains(events[restores+1:], "restore") {
			t.Fatalf("restore not called exactly once: %v", events)
		}
		if slices.Index(events, "restore") > slices.Index(events, "detach") {
			t.Fatalf("detached before the terminal was restored: %v", events)
		}
	}
}
