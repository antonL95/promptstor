package doctor

import (
	"errors"
	"fmt"
	"io"
)

type key int

const (
	keyOther key = iota
	keyUp
	keyDown
	keyLeft
	keyRight
	keySpace
	keyAll
	keyEnter
	keyYes
	keyNo
	keyCancel
)

const (
	byteCtrlC  = 0x03
	byteEscape = 0x1b
)

const readSize = 256

type keyReader struct {
	in        io.Reader
	pending   []byte
	truncated bool
}

func (r *keyReader) next() (key, error) {
	for {
		escapeMayContinue := r.truncated && len(r.pending) == 1 && r.pending[0] == byteEscape
		if k, size := parseKey(r.pending); size > 0 && !escapeMayContinue {
			r.pending = r.pending[size:]
			return k, nil
		}
		if err := r.fill(); err != nil {
			return keyOther, err
		}
	}
}

func (r *keyReader) fill() error {
	chunk := make([]byte, readSize)
	n, err := r.in.Read(chunk)
	r.truncated = n == len(chunk)
	r.pending = append(r.pending, chunk[:n]...)
	switch {
	case n > 0:
		return nil
	case errors.Is(err, io.EOF):
		return ErrNoAnswer
	case err != nil:
		return fmt.Errorf("read key: %w", err)
	}
	return nil
}

func parseKey(b []byte) (key, int) {
	if len(b) == 0 {
		return keyOther, 0
	}
	switch b[0] {
	case byteCtrlC:
		return keyCancel, 1
	case byteEscape:
		return parseEscape(b)
	case '\r', '\n':
		return keyEnter, 1
	case ' ':
		return keySpace, 1
	case 'a', 'A':
		return keyAll, 1
	case 'y', 'Y':
		return keyYes, 1
	case 'n', 'N':
		return keyNo, 1
	}
	return keyOther, 1
}

func parseEscape(b []byte) (key, int) {
	if len(b) == 1 || (b[1] != '[' && b[1] != 'O') {
		return keyCancel, 1
	}
	for at := 2; at < len(b); at++ {
		if b[at] >= 0x40 && b[at] <= 0x7e {
			return arrow(b[at]), at + 1
		}
		if b[at] < 0x20 || b[at] > 0x3f {
			return keyOther, at
		}
	}
	return keyOther, 0
}

func arrow(final byte) key {
	switch final {
	case 'A':
		return keyUp
	case 'B':
		return keyDown
	case 'C':
		return keyRight
	case 'D':
		return keyLeft
	}
	return keyOther
}
