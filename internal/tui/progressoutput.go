package tui

import (
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type terminalFile interface {
	io.ReadWriteCloser
	Fd() uintptr
}

type requestlessFile struct{ terminalFile }

func (f requestlessFile) Write(frame []byte) (int, error) {
	return writeWithoutRequests(f.terminalFile, frame)
}

type requestlessWriter struct{ to io.Writer }

func (w requestlessWriter) Write(frame []byte) (int, error) {
	return writeWithoutRequests(w.to, frame)
}

func withoutTerminalRequests(out io.Writer) io.Writer {
	if file, found := out.(terminalFile); found {
		return requestlessFile{file}
	}
	return requestlessWriter{out}
}

func writeWithoutRequests(to io.Writer, frame []byte) (int, error) {
	requests := strings.NewReplacer(
		ansi.RequestModeSynchronizedOutput, "",
		ansi.RequestModeUnicodeCore, "",
		ansi.RequestKittyKeyboard, "",
		ansi.KittyKeyboard(ansi.KittyDisambiguateEscapeCodes, 1), "",
		ansi.SetModifyOtherKeys2, "",
	)
	if _, err := io.WriteString(to, requests.Replace(string(frame))); err != nil {
		return 0, fmt.Errorf("draw the spinner: %w", err)
	}
	return len(frame), nil
}
