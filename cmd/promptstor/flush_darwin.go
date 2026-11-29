package main

import (
	"fmt"

	"golang.org/x/sys/unix"
)

const flushReadQueue = 0x1

func (t stdinTerminal) DiscardInput() error {
	if err := unix.IoctlSetPointerInt(t.fd, unix.TIOCFLUSH, flushReadQueue); err != nil {
		return fmt.Errorf("flush terminal input: %w", err)
	}
	return nil
}
