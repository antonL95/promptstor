package doctor

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

const DetailSep = "\t"

func SplitOption(opt string) (label, detail, unticked string) {
	label, rest, _ := strings.Cut(opt, DetailSep)
	detail, unticked, _ = strings.Cut(rest, DetailSep)
	return label, detail, unticked
}

var (
	ErrNoAnswer   = errors.New("no answer")
	ErrCancelled  = errors.New("cancelled")
	errNoTerminal = errors.New("doctor needs a terminal or --yes")
)

type Signalled struct {
	Signal os.Signal
}

func (s Signalled) Error() string { return fmt.Sprintf("%v by signal: %v", ErrCancelled, s.Signal) }

func (s Signalled) Unwrap() error { return ErrCancelled }

type Terminal interface {
	Size() (cols, rows int, err error)
	DiscardInput() error
}

type Prompter interface {
	Select(q string, opts []string, def int) (int, error)
	MultiSelect(q string, opts []string, defs []int) ([]int, error)
	Confirm(q string, def bool) (bool, error)
	Pick(q string, rows []PickRow) ([]int, error)
}

type PickRow struct {
	Label   string
	Options []string
	Chosen  int
	Details []string
}

func chosenOf(rows []PickRow) []int {
	chosen := make([]int, len(rows))
	for i, row := range rows {
		chosen[i] = min(max(row.Chosen, 0), max(len(row.Options)-1, 0))
	}
	return chosen
}

type linePrompter struct {
	in    *bufio.Reader
	out   io.Writer
	isTTY bool
	yes   bool
}

func LinePrompter(in io.Reader, out io.Writer, isTTY bool, yes bool) Prompter {
	return &linePrompter{in: bufio.NewReader(in), out: out, isTTY: isTTY, yes: yes}
}

func (p *linePrompter) Select(q string, opts []string, def int) (int, error) {
	if err := p.ready(); err != nil {
		return 0, err
	}
	p.options(q, opts)
	if p.yes {
		p.printf("%s: %s (--yes)\n", q, inParens(opts[def]))
		return def, nil
	}
	for {
		line, err := p.ask(fmt.Sprintf("choose [%d]: ", def+1))
		if err != nil {
			return 0, err
		}
		if line == "" {
			return def, nil
		}
		if at, ok := pick(line, opts); ok {
			return at, nil
		}
		p.printf("answer with a number from 1 to %d or a label\n", len(opts))
	}
}

func (p *linePrompter) MultiSelect(q string, opts []string, defs []int) ([]int, error) {
	if err := p.ready(); err != nil {
		return nil, err
	}
	opts = atTicks(opts, defs)
	p.options(q, opts)
	if p.yes {
		var labels []string
		for _, at := range defs {
			labels = append(labels, inParens(opts[at]))
		}
		p.printf("%s: %s (--yes)\n", q, strings.Join(labels, ", "))
		return defs, nil
	}
	var shown []string
	for _, at := range defs {
		shown = append(shown, strconv.Itoa(at+1))
	}
	for {
		line, err := p.ask(fmt.Sprintf("choose, separated by commas [%s]: ", strings.Join(shown, ",")))
		if err != nil {
			return nil, err
		}
		if line == "" {
			return defs, nil
		}
		if picked, ok := pickAll(line, opts); ok {
			return picked, nil
		}
		p.printf("answer with numbers from 1 to %d or labels, separated by commas\n", len(opts))
	}
}

func (p *linePrompter) Confirm(q string, def bool) (bool, error) {
	if err := p.ready(); err != nil {
		return false, err
	}
	hint := "y/N"
	if def {
		hint = "Y/n"
	}
	if p.yes {
		p.printf("%s [%s]: %s (--yes)\n", q, hint, yesNo(def))
		return def, nil
	}
	for {
		line, err := p.ask(fmt.Sprintf("%s [%s]: ", q, hint))
		if err != nil {
			return false, err
		}
		switch strings.ToLower(line) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		p.printf("answer yes or no\n")
	}
}

func (p *linePrompter) Pick(q string, rows []PickRow) ([]int, error) {
	if err := p.ready(); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	chosen := chosenOf(rows)
	p.printf("%s\n", q)
	for i, row := range rows {
		shown := make([]string, len(row.Options))
		for at, opt := range row.Options {
			shown[at] = opt
			if at == chosen[i] {
				shown[at] = "[" + opt + "]"
			}
		}
		p.printf("  %d) %s: %s\n", i+1, row.Label, strings.Join(shown, " | "))
	}
	if p.yes {
		p.printf("%s: kept as shown (--yes)\n", q)
		return chosen, nil
	}
	for {
		line, err := p.ask("change with row=version, separated by commas [keep]: ")
		if err != nil {
			return nil, err
		}
		if line == "" {
			return chosen, nil
		}
		if picked, ok := pickRows(line, rows, chosen); ok {
			return picked, nil
		}
		p.printf("answer with row=version, for example 1=2 or %s=%s\n", rows[0].Label, rows[0].Options[0])
	}
}

func pickRows(answer string, rows []PickRow, chosen []int) ([]int, bool) {
	picked := slices.Clone(chosen)
	labels := make([]string, len(rows))
	for i, row := range rows {
		labels[i] = row.Label
	}
	for part := range strings.SplitSeq(answer, ",") {
		row, opt, found := strings.Cut(part, "=")
		if !found {
			return nil, false
		}
		at, ok := pick(strings.TrimSpace(row), labels)
		if !ok {
			return nil, false
		}
		version, ok := pick(strings.TrimSpace(opt), rows[at].Options)
		if !ok {
			return nil, false
		}
		picked[at] = version
	}
	return picked, true
}

func (p *linePrompter) ready() error {
	if !p.isTTY && !p.yes {
		return errNoTerminal
	}
	return nil
}

func (p *linePrompter) options(q string, opts []string) {
	p.printf("%s\n", q)
	for i, opt := range opts {
		p.printf("  %d) %s\n", i+1, inParens(opt))
	}
}

func atTicks(opts []string, ticked []int) []string {
	shown := slices.Clone(opts)
	for at, opt := range opts {
		label, detail, unticked := SplitOption(opt)
		if unticked == "" {
			continue
		}
		if !slices.Contains(ticked, at) {
			detail = unticked
		}
		shown[at] = label + DetailSep + detail
	}
	return shown
}

func inParens(opt string) string {
	label, detail, found := strings.Cut(opt, DetailSep)
	if !found {
		return label
	}
	return fmt.Sprintf("%s (%s)", label, detail)
}

func (p *linePrompter) ask(prompt string) (string, error) {
	p.printf("%s", prompt)
	line, err := p.in.ReadString('\n')
	if errors.Is(err, io.EOF) && line == "" {
		return "", ErrNoAnswer
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read answer: %w", err)
	}
	return strings.TrimSpace(line), nil
}

func (p *linePrompter) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(p.out, format, args...)
}

func pick(answer string, opts []string) (int, bool) {
	if n, err := strconv.Atoi(answer); err == nil {
		return n - 1, n >= 1 && n <= len(opts)
	}
	at := slices.IndexFunc(opts, func(opt string) bool {
		label, _, _ := strings.Cut(opt, DetailSep)
		return strings.EqualFold(label, answer) || strings.EqualFold(inParens(opt), answer)
	})
	if at >= 0 {
		return at, true
	}
	return onlyStartingWith(answer, opts)
}

func onlyStartingWith(answer string, opts []string) (int, bool) {
	found, matches := -1, 0
	for at, opt := range opts {
		if answer != "" && strings.HasPrefix(strings.ToLower(opt), strings.ToLower(answer)) {
			found, matches = at, matches+1
		}
	}
	return found, matches == 1
}

func pickAll(answer string, opts []string) ([]int, bool) {
	var picked []int
	for part := range strings.SplitSeq(answer, ",") {
		at, ok := pick(strings.TrimSpace(part), opts)
		if !ok {
			return nil, false
		}
		if !slices.Contains(picked, at) {
			picked = append(picked, at)
		}
	}
	return picked, true
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}
