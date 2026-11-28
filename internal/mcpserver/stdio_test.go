package mcpserver

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const listRequest = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed pipe") }

func drainTransport(t *testing.T, w io.Writer, limit time.Duration) *mcp.IOTransport {
	t.Helper()
	transport, ok := newStdioTransport(context.Background(), strings.NewReader(listRequest), w, limit).(*mcp.IOTransport)
	if !ok {
		t.Fatal("not an IO transport")
	}
	return transport
}

func readsToEOF(t *testing.T, r io.Reader) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(r)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("read: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the reader still waits for an answer at end of input")
	}
}

func TestDrainStopsWaitingWhenAnAnswerCannotBeWritten(t *testing.T) {
	transport := drainTransport(t, failingWriter{}, time.Hour)
	buffer := make([]byte, 256)
	if _, err := transport.Reader.Read(buffer); err != nil {
		t.Fatal(err)
	}
	if _, err := transport.Writer.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n")); err == nil {
		t.Fatal("the write did not fail")
	}

	readsToEOF(t, transport.Reader)
}

func TestDrainMatchesANumericIDWrittenDifferently(t *testing.T) {
	p := &pending{ids: map[string]bool{}}
	p.cond = sync.NewCond(&p.mu)
	p.received([]byte(`{"jsonrpc":"2.0","id":1.0,"method":"tools/list"}`))
	p.answered([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))

	if len(p.ids) != 0 {
		t.Errorf("still pending %v", p.ids)
	}
}

func TestDrainGivesUpAfterTheLimit(t *testing.T) {
	transport := drainTransport(t, io.Discard, 50*time.Millisecond)

	readsToEOF(t, transport.Reader)
}

func TestDrainEndsItsWatcherOnClose(t *testing.T) {
	transport := drainTransport(t, io.Discard, time.Hour)
	reader, ok := transport.Reader.(*drainingReader)
	if !ok {
		t.Fatal("not a draining reader")
	}

	if err := transport.Reader.Close(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-reader.p.stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("the context watcher is still running after Close")
	}
}
