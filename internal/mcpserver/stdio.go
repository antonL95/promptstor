package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func StdioTransport(ctx context.Context, r io.Reader, w io.Writer) mcp.Transport {
	p := &pending{ids: map[string]bool{}, ctx: ctx}
	p.cond = sync.NewCond(&p.mu)
	go func() {
		<-ctx.Done()
		p.mu.Lock()
		p.cond.Broadcast()
		p.mu.Unlock()
	}()
	return &mcp.IOTransport{
		Reader: &drainingReader{r: r, p: p},
		Writer: &answeringWriter{w: w, p: p},
	}
}

type pending struct {
	mu   sync.Mutex
	cond *sync.Cond
	ids  map[string]bool
	ctx  context.Context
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
			delete(p.ids, string(e.Params.RequestID))
		case e.Method != "" && len(e.ID) > 0 && string(e.ID) != "null":
			p.ids[string(e.ID)] = true
		}
	}
	p.cond.Broadcast()
}

func (p *pending) answered(line []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range envelopes(line) {
		if e.Method == "" && len(e.ID) > 0 {
			delete(p.ids, string(e.ID))
		}
	}
	p.cond.Broadcast()
}

func (p *pending) wait() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(p.ids) > 0 && p.ctx.Err() == nil {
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

func (d *drainingReader) Close() error { return nil }

type answeringWriter struct {
	w     io.Writer
	p     *pending
	lines lineSplitter
}

func (a *answeringWriter) Write(b []byte) (int, error) {
	n, err := a.w.Write(b)
	a.lines.feed(b[:n], a.p.answered)
	return n, err
}

func (a *answeringWriter) Close() error { return nil }
