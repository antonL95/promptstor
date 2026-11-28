package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strconv"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const drainLimit = 30 * time.Second

func StdioTransport(ctx context.Context, r io.Reader, w io.Writer) mcp.Transport {
	return newStdioTransport(ctx, r, w, drainLimit)
}

func newStdioTransport(ctx context.Context, r io.Reader, w io.Writer, limit time.Duration) mcp.Transport {
	p := &pending{ids: map[string]bool{}, ctx: ctx, limit: limit, done: make(chan struct{}), stopped: make(chan struct{})}
	p.cond = sync.NewCond(&p.mu)
	go p.watch()
	return &mcp.IOTransport{
		Reader: &drainingReader{r: r, p: p},
		Writer: &answeringWriter{w: w, p: p},
	}
}

type pending struct {
	mu      sync.Mutex
	cond    *sync.Cond
	ids     map[string]bool
	ctx     context.Context
	limit   time.Duration
	broken  bool
	expired bool
	done    chan struct{}
	once    sync.Once
	stopped chan struct{}
}

func (p *pending) watch() {
	defer close(p.stopped)
	select {
	case <-p.ctx.Done():
	case <-p.done:
	}
	p.mu.Lock()
	p.cond.Broadcast()
	p.mu.Unlock()
}

func (p *pending) stop() {
	p.once.Do(func() { close(p.done) })
}

func (p *pending) fail() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.broken = true
	p.cond.Broadcast()
}

func idKey(id json.RawMessage) string {
	var value any
	if json.Unmarshal(id, &value) != nil {
		return string(id)
	}
	if number, ok := value.(float64); ok {
		return strconv.FormatFloat(number, 'g', -1, 64)
	}
	return string(id)
}

type envelope struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		RequestID json.RawMessage `json:"requestId"`
	} `json:"params"`
}

func (p *pending) received(line []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range envelopes(line) {
		switch {
		case e.Method == "notifications/cancelled" && len(e.Params.RequestID) > 0:
			delete(p.ids, idKey(e.Params.RequestID))
		case e.Method != "" && len(e.ID) > 0 && string(e.ID) != "null":
			p.ids[idKey(e.ID)] = true
		}
	}
	p.cond.Broadcast()
}

func (p *pending) answered(line []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range envelopes(line) {
		if e.Method == "" && len(e.ID) > 0 {
			delete(p.ids, idKey(e.ID))
		}
	}
	p.cond.Broadcast()
}

func (p *pending) wait() {
	timer := time.AfterFunc(p.limit, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.expired = true
		p.cond.Broadcast()
	})
	defer timer.Stop()
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(p.ids) > 0 && p.ctx.Err() == nil && !p.broken && !p.expired {
		select {
		case <-p.done:
			return
		default:
		}
		p.cond.Wait()
	}
}

func envelopes(line []byte) []envelope {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	if line[0] == '[' {
		var batch []envelope
		if json.Unmarshal(line, &batch) != nil {
			return nil
		}
		return batch
	}
	var one envelope
	if json.Unmarshal(line, &one) != nil {
		return nil
	}
	return []envelope{one}
}

type lineSplitter struct{ partial []byte }

func (s *lineSplitter) feed(data []byte, each func([]byte)) {
	s.partial = append(s.partial, data...)
	for {
		i := bytes.IndexByte(s.partial, '\n')
		if i < 0 {
			return
		}
		each(s.partial[:i])
		s.partial = s.partial[i+1:]
	}
}

func (s *lineSplitter) flush(each func([]byte)) {
	if len(s.partial) > 0 {
		each(s.partial)
		s.partial = nil
	}
}

type drainingReader struct {
	r     io.Reader
	p     *pending
	lines lineSplitter
}

func (d *drainingReader) Read(b []byte) (int, error) {
	n, err := d.r.Read(b)
	if n > 0 {
		d.lines.feed(b[:n], d.p.received)
	}
	if err == io.EOF {
		d.lines.flush(d.p.received)
		if n > 0 {
			return n, nil
		}
		d.p.wait()
	}
	return n, err
}

func (d *drainingReader) Close() error {
	d.p.stop()
	return nil
}

type answeringWriter struct {
	w     io.Writer
	p     *pending
	lines lineSplitter
}

func (a *answeringWriter) Write(b []byte) (int, error) {
	n, err := a.w.Write(b)
	a.lines.feed(b[:n], a.p.answered)
	if err != nil {
		a.p.fail()
	}
	return n, err
}

func (a *answeringWriter) Close() error { return nil }
