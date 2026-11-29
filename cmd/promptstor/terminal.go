package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"

	"golang.org/x/term"

	"github.com/antonL95/promptstor/internal/doctor"
)

type stdinTerminal struct {
	fd int
}

func promptTerminal() doctor.Terminal {
	if runtime.GOOS == "windows" {
		return nil
	}
	return stdinTerminal{fd: int(os.Stdin.Fd())}
}

func (t stdinTerminal) MakeRaw() (func() error, error) {
	signals := watchTermination()
	detach := func() { signal.Stop(signals) }
	state, err := term.MakeRaw(t.fd)
	if err != nil {
		stop := restoreOnSignal(signals, detach, func() error { return nil }, raiseAgain)
		return nil, errors.Join(fmt.Errorf("enter raw mode: %w", err), stop())
	}
	restore := func() error { return term.Restore(t.fd, state) }
	return restoreOnSignal(signals, detach, restore, raiseAgain), nil
}

func (t stdinTerminal) Size() (cols, rows int, err error) {
	cols, rows, err = term.GetSize(t.fd)
	if err != nil {
		return 0, 0, fmt.Errorf("read terminal size: %w", err)
	}
	return cols, rows, nil
}

func isTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}
