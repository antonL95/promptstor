package main

import (
	"fmt"
	"os"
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
	state, err := term.MakeRaw(t.fd)
	if err != nil {
		return nil, fmt.Errorf("enter raw mode: %w", err)
	}
	return func() error { return term.Restore(t.fd, state) }, nil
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
