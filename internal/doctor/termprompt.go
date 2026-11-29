package doctor

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

var ErrCancelled = errors.New("cancelled")

type Terminal interface {
	MakeRaw() (restore func() error, err error)
	Size() (cols, rows int, err error)
}

const (
	fallbackCols = 80
	fallbackRows = 24
	hintSelect   = "up/down move, enter choose, esc cancel"
	hintMulti    = "up/down move, space tick, a all, enter done, esc cancel"
)

type termPrompter struct {
	keys     keyReader
	out      io.Writer
	term     Terminal
	writeErr error
}

func TermPrompter(in io.Reader, out io.Writer, t Terminal) Prompter {
	return &termPrompter{keys: keyReader{in: in}, out: out, term: t}
}

type list struct {
	options []string
	ticked  []bool
	at      int
	top     int
	header  int
	drawn   int
}

func (p *termPrompter) Select(q string, opts []string, def int) (int, error) {
	if len(opts) == 0 {
		return 0, fmt.Errorf("ask %q: nothing to choose from", q)
	}
	l := &list{options: opts, at: min(max(def, 0), len(opts)-1)}
	err := p.raw(func() error {
		return p.choose(q, l, func(key) {}, func() string { return opts[l.at] })
	})
	if err != nil {
		return 0, err
	}
	return l.at, nil
}

func (p *termPrompter) MultiSelect(q string, opts []string, defs []int) ([]int, error) {
	l := &list{options: opts, ticked: make([]bool, len(opts))}
	for _, at := range defs {
		if at >= 0 && at < len(opts) {
			l.ticked[at] = true
		}
	}
	toggle := func(k key) {
		switch {
		case k == keySpace && len(opts) > 0:
			l.ticked[l.at] = !l.ticked[l.at]
		case k == keyAll:
			all := !slices.Contains(l.ticked, false)
			for at := range l.ticked {
				l.ticked[at] = !all
			}
		}
	}
	err := p.raw(func() error { return p.choose(q, l, toggle, l.tickedLabels) })
	if err != nil {
		return nil, err
	}
	return l.tickedIndexes(), nil
}

func (p *termPrompter) Confirm(q string, def bool) (bool, error) {
	hint := "y/N"
	if def {
		hint = "Y/n"
	}
	answer := def
	err := p.raw(func() error {
		line := p.answerLine(fmt.Sprintf("%s [%s]: ", q, hint))
		show := func(shown string) { p.write("\r\x1b[K" + line + shown) }
		for {
			k, err := p.nextKey()
			if err != nil {
				p.write("\r\n")
				return err
			}
			switch k {
			case keyCancel:
				show("cancelled\r\n")
				return ErrCancelled
			case keyYes, keyNo:
				answer = k == keyYes
				show(yesNo(answer))
			case keyEnter:
				show(yesNo(answer) + "\r\n")
				return p.writeErr
			}
		}
	})
	if err != nil {
		return false, err
	}
	return answer, nil
}

func (p *termPrompter) answerLine(prompt string) string {
	const longestAnswer = len("yes")
	cols, _ := p.size()
	lines := wrap(prompt, cols-1)
	if textColumns(lines[len(lines)-1])+longestAnswer > cols-1 {
		lines = append(lines, "")
	}
	p.write(strings.Join(lines, "\r\n"))
	return lines[len(lines)-1]
}

func (p *termPrompter) raw(ask func() error) (err error) {
	restore, err := p.term.MakeRaw()
	if err != nil {
		return fmt.Errorf("set up terminal: %w", err)
	}
	defer func() {
		if restoreErr := restore(); restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("restore terminal: %w", restoreErr))
		}
	}()
	return ask()
}

func (p *termPrompter) choose(q string, l *list, other func(key), answer func() string) error {
	p.header(q, l)
	for {
		p.draw(l)
		k, err := p.nextKey()
		if err != nil {
			p.erase(l)
			return err
		}
		switch k {
		case keyUp:
			l.at = max(l.at-1, 0)
		case keyDown:
			l.at = max(min(l.at+1, len(l.options)-1), 0)
		case keyEnter:
			cols, _ := p.size()
			p.erase(l)
			p.write(truncate("> "+answer(), cols-1) + "\r\n")
			return p.writeErr
		case keyCancel:
			p.erase(l)
			p.write("cancelled\r\n")
			return ErrCancelled
		default:
			other(k)
		}
	}
}

func (p *termPrompter) header(q string, l *list) {
	cols, _ := p.size()
	lines := wrap(q, cols-1)
	l.header = len(lines)
	p.write(strings.Join(lines, "\r\n") + "\r\n")
}

func (p *termPrompter) draw(l *list) {
	cols, rows := p.size()
	hint := hintSelect
	if l.ticked != nil {
		hint = hintMulti
	}
	height := l.window(rows)
	if height < len(l.options) {
		hint = fmt.Sprintf("%d/%d  %s", l.at+1, len(l.options), hint)
	}
	var block strings.Builder
	if l.drawn > 0 {
		fmt.Fprintf(&block, "\x1b[%dA\x1b[J", l.drawn)
	}
	for at := l.top; at < l.top+height; at++ {
		fmt.Fprintf(&block, "%s\r\n", truncate(l.line(at), cols-1))
	}
	fmt.Fprintf(&block, "%s\r\n", truncate(hint, cols-1))
	l.drawn = height + 1
	p.write(block.String())
}

func (p *termPrompter) erase(l *list) {
	if l.drawn > 0 {
		p.write(fmt.Sprintf("\x1b[%dA\x1b[J", l.drawn))
		l.drawn = 0
	}
}

func (p *termPrompter) nextKey() (key, error) {
	if p.writeErr != nil {
		return keyOther, p.writeErr
	}
	return p.keys.next()
}

func (p *termPrompter) write(s string) {
	if p.writeErr != nil {
		return
	}
	if _, err := io.WriteString(p.out, s); err != nil {
		p.writeErr = fmt.Errorf("print question: %w", err)
	}
}

func (p *termPrompter) size() (cols, rows int) {
	cols, rows, err := p.term.Size()
	if err != nil || cols < 2 || rows < 1 {
		return fallbackCols, fallbackRows
	}
	return cols, rows
}

func (l *list) window(rows int) int {
	const hintAndCursor, preferred = 2, 5
	available := max(rows-hintAndCursor-l.header, min(preferred, rows-hintAndCursor), 1)
	height := min(available, len(l.options))
	l.top = min(l.top, l.at, len(l.options)-height)
	l.top = max(l.top, l.at-height+1, 0)
	return height
}

func (l *list) line(at int) string {
	cursor := "  "
	if at == l.at {
		cursor = "> "
	}
	if l.ticked == nil {
		return cursor + l.options[at]
	}
	box := "[ ] "
	if l.ticked[at] {
		box = "[x] "
	}
	return cursor + box + l.options[at]
}

func (l *list) tickedIndexes() []int {
	var picked []int
	for at, ticked := range l.ticked {
		if ticked {
			picked = append(picked, at)
		}
	}
	return picked
}

func (l *list) tickedLabels() string {
	var labels []string
	for _, at := range l.tickedIndexes() {
		labels = append(labels, l.options[at])
	}
	if len(labels) == 0 {
		return "none"
	}
	return strings.Join(labels, ", ")
}
