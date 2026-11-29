package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"syscall"
	"testing"

	"github.com/antonL95/promptstor/internal/cli"
	"github.com/antonL95/promptstor/internal/doctor"
)

func TestExitStatusRaisesOnlyTheSignalThatKilledAPrompt(t *testing.T) {
	cases := map[string]struct {
		err    error
		status int
		raised []os.Signal
	}{
		"killed": {
			err:    errors.Join(doctor.Signalled{Signal: syscall.SIGTERM}, cli.ExitCode(130)),
			status: 130,
			raised: []os.Signal{syscall.SIGTERM},
		},
		"hung up, wrapped": {
			err:    errors.Join(fmt.Errorf("ask: %w", doctor.Signalled{Signal: syscall.SIGHUP}), cli.ExitCode(130)),
			status: 130,
			raised: []os.Signal{syscall.SIGHUP},
		},
		"cancelled by a key": {err: cli.ExitCode(130), status: 130},
		"drift":              {err: cli.ExitCode(1), status: 1},
		"failure":            {err: errors.New("broken"), status: 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var raised []os.Signal

			status := exitStatus(tc.err, func(sig os.Signal) { raised = append(raised, sig) })

			if status != tc.status || !slices.Equal(raised, tc.raised) {
				t.Errorf("status %d, raised %v; want %d, %v", status, raised, tc.status, tc.raised)
			}
		})
	}
}

const raiseInChild = "PROMPTSTOR_TEST_RAISE"

func TestRaiseAgainKillsTheProcessWithTheSignal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows has no signals to raise")
	}
	signals := map[string]syscall.Signal{"term": syscall.SIGTERM, "hup": syscall.SIGHUP}
	if sig, child := signals[os.Getenv(raiseInChild)]; child {
		signal.Notify(make(chan os.Signal, 1), sig)
		raiseAgain(sig)
		os.Exit(0)
	}
	for name, sig := range signals {
		t.Run(name, func(t *testing.T) {
			if signal.Ignored(sig) {
				t.Skip("the signal is ignored here")
			}
			child := exec.Command(os.Args[0], "-test.run=^TestRaiseAgainKillsTheProcessWithTheSignal$")
			child.Env = append(os.Environ(), raiseInChild+"="+name)

			err := child.Run()

			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatalf("the child ended with %v, want death by %v", err, sig)
			}
			status, ok := exit.Sys().(syscall.WaitStatus)
			if !ok || !status.Signaled() || status.Signal() != sig {
				t.Errorf("the child ended with %v, want death by %v", exit, sig)
			}
		})
	}
}
