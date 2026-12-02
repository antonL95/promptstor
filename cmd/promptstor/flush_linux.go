package main

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func (t stdinTerminal) DiscardInput() error {
	if err := unix.IoctlSetInt(t.fd, unix.TCFLSH, unix.TCIFLUSH); err != nil {
		return fmt.Errorf("flush terminal input: %w", err)
	}
	return nil
}
