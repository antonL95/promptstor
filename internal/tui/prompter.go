package tui

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/antonL95/promptstor/internal/doctor"
)

const (
	fallbackColumns = 80
	fallbackRows    = 24
	detailLines     = 10
	minAnswer       = 20
	multiMarks      = 6
)

const (
	ansiWhite       = 7
	ansiBrightBlack = 8
	lastANSIColour  = 15
)

type Prompter struct {
	in              io.Reader
	out             io.Writer
	term            doctor.Terminal
	environ         []string
	profile         colorprofile.Profile
	dark            bool
	backgroundKnown bool
}

func New(in io.Reader, out io.Writer, term doctor.Terminal, getenv func(string) string) *Prompter {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	var environ []string
	for _, name := range []string{"NO_COLOR", "TERM", "COLORTERM"} {
		if value := getenv(name); value != "" {
			environ = append(environ, name+"="+value)
		}
	}
	dark, known := darkFromColorFGBG(getenv("COLORFGBG"))
	return &Prompter{
		in:              in,
		out:             out,
		term:            term,
		environ:         environ,
		profile:         limitProfile(colorprofile.Detect(out, environ), getenv),
		dark:            dark || !known,
		backgroundKnown: known,
	}
}

func darkFromColorFGBG(value string) (dark, known bool) {
	fields := strings.Split(value, ";")
	if len(fields) < 2 {
		return false, false
	}
	background, err := strconv.Atoi(fields[len(fields)-1])
	if err != nil || background < 0 || background > lastANSIColour {
		return false, false
	}
	return background < ansiWhite || background == ansiBrightBlack, true
}

func limitProfile(detected colorprofile.Profile, getenv func(string) string) colorprofile.Profile {
	switch {
	case getenv("TERM") == "dumb":
		return colorprofile.NoTTY
	case getenv("NO_COLOR") != "":
		return min(detected, colorprofile.ASCII)
	}
	return detected
}

func (p *Prompter) coloured() bool { return p.profile > colorprofile.ASCII }

func (p *Prompter) styles() styles { return stylesFor(p.dark) }

func (p *Prompter) Select(q string, opts []string, def int) (int, error) {
	if len(opts) == 0 {
		return 0, fmt.Errorf("ask %q: nothing to choose from", q)
	}
	at := min(max(def, 0), len(opts)-1)
	if err := p.run(q, p.selectScreen(q, opts, &at)); err != nil {
		return 0, err
	}
	title, _ := splitQuestion(q)
	p.settle(title, parseOptions(opts, uncut)[at].label)
	return at, nil
}

func (p *Prompter) selectScreen(q string, opts []string, at *int) *screen {
	title, description := splitQuestion(q)
	parsed := parseOptions(opts, uncut)
	field := huh.NewSelect[int]().Title(title).Description(description).Options(indexed(parsed)...).Value(at)
	s := p.screen(listTheme(p.styles), huh.NewDefaultKeyMap(), huh.NewGroup(field))
	s.options = parsed
	s.reselect = func() { field.Value(at) }
	s.chips = []chip{{"↑↓", "move"}, {"enter", "choose"}, {"esc", "cancel"}}
	return s
}

func (p *Prompter) MultiSelect(q string, opts []string, defs []int) ([]int, error) {
	if len(opts) == 0 {
		return nil, nil
	}
	picked := slices.Clone(defs)
	if err := p.run(q, p.multiSelectScreen(q, opts, &picked)); err != nil {
		return nil, err
	}
	title, _ := splitQuestion(q)
	p.settle(title, labelsOf(parseOptions(opts, uncut), picked))
	if len(picked) == 0 {
		return nil, nil
	}
	return picked, nil
}

func (p *Prompter) multiSelectScreen(q string, opts []string, picked *[]int) *screen {
	title, description := splitQuestion(q)
	parsed := parseOptions(opts, p.width()-multiMarks)
	field := huh.NewMultiSelect[int]().
		Title(title).
		Description(description).
		Options(indexed(parsed)...).
		Value(picked).
		Height(p.headerRows(title, description) + len(parsed))
	s := p.screen(listTheme(p.styles), huh.NewDefaultKeyMap(), huh.NewGroup(field))
	s.options = parsed
	s.ticked = func(at int) bool { return slices.Contains(*picked, at) }
	s.selectsAll = true
	s.tally = func() string { return fmt.Sprintf("%d of %d", len(*picked), len(parsed)) }
	s.chips = []chip{{"space", "tick"}, {"a", "all"}, {"/", "filter"}, {"enter", "done"}, {"esc", "cancel"}}
	return s
}

func (p *Prompter) headerRows(title, description string) int {
	rows := lipgloss.Height(lipgloss.Wrap(title, p.width(), ""))
	if description != "" {
		rows += lipgloss.Height(lipgloss.Wrap(description, p.width(), "")) + 1
	}
	return rows
}

func (p *Prompter) Confirm(q string, def bool) (bool, error) {
	answer := def
	if err := p.run(q, p.confirmScreen(q, &answer)); err != nil {
		return false, err
	}
	title, _ := splitQuestion(q)
	reply := "no"
	if answer {
		reply = "yes"
	}
	p.settle(title, reply)
	return answer, nil
}

func (p *Prompter) confirmScreen(q string, answer *bool) *screen {
	title, description := splitQuestion(q)
	field := huh.NewConfirm().Title(title).Description(description).
		Affirmative("Yes").Negative("No").
		WithButtonAlignment(lipgloss.Left).Value(answer)
	s := p.screen(confirmTheme(p.styles), huh.NewDefaultKeyMap(), huh.NewGroup(field))
	s.staged = answer
	s.chips = []chip{{"←→", "choose"}, {"y/n + enter", "answer"}, {"esc", "cancel"}}
	return s
}

func (p *Prompter) Pick(q string, rows []doctor.PickRow) ([]int, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	chosen := make([]int, len(rows))
	for at, row := range rows {
		if len(row.Options) == 0 {
			return nil, fmt.Errorf("ask %q: nothing to choose from for %s", q, row.Label)
		}
		chosen[at] = min(max(row.Chosen, 0), len(row.Options)-1)
	}
	if err := p.run(q, p.pickScreen(q, rows, chosen)); err != nil {
		return nil, err
	}
	title, _ := splitQuestion(q)
	answers := make([]string, len(rows))
	for at, row := range rows {
		answers[at] = doctor.Printable(row.Label) + ": " + parseOptions(row.Options, uncut)[chosen[at]].label
	}
	p.settle(title, strings.Join(answers, ", "))
	return chosen, nil
}

func (p *Prompter) pickScreen(q string, rows []doctor.PickRow, chosen []int) *screen {
	fields := make([]huh.Field, len(rows))
	selects := make([]*huh.Select[int], len(rows))
	for at, row := range rows {
		selects[at] = huh.NewSelect[int]().
			Title(doctor.Printable(row.Label)).
			Options(indexed(parseOptions(row.Options, uncut))...).
			Inline(true).
			Value(&chosen[at])
		fields[at] = selects[at]
	}
	title, description := splitQuestion(q)
	group := huh.NewGroup(fields...).Title(title).Description(description)
	keys := huh.NewDefaultKeyMap()
	keys.Select.Prev = key.NewBinding(key.WithKeys("shift+tab", "up"), key.WithHelp("↑", "back"))
	keys.Select.Next = key.NewBinding(key.WithKeys("enter", "tab", "down"), key.WithHelp("enter", "next"))
	s := p.screen(pickTheme(p.styles), keys, group)
	s.chips = []chip{{"↑↓", "row"}, {"←→", "choose"}, {"enter", "next"}, {"esc", "cancel"}}
	focused := func() int {
		field := s.form.GetFocusedField()
		return slices.IndexFunc(fields, func(f huh.Field) bool { return f == field })
	}
	s.reselect = func() {
		if at := focused(); at >= 0 {
			selects[at].Value(&chosen[at])
		}
	}
	for _, row := range rows {
		for at := range row.Details {
			s.detailRows = max(s.detailRows, len(p.detailsOf(row, at))+1)
		}
	}
	s.details = func() []string {
		at := focused()
		if at < 0 {
			return nil
		}
		return p.detailsOf(rows[at], chosen[at])
	}
	return s
}

func (p *Prompter) detailsOf(row doctor.PickRow, chosen int) []string {
	if chosen >= len(row.Details) || row.Details[chosen] == "" {
		return nil
	}
	lines := strings.Split(printableLines(row.Details[chosen]), "\n")
	lines = lines[:min(len(lines), detailLines)]
	for at, line := range lines {
		lines[at] = shorten(line, p.width()-1)
	}
	return lines
}

func (p *Prompter) DiscardInput() error {
	if err := p.term.DiscardInput(); err != nil {
		return fmt.Errorf("discard typed ahead input: %w", err)
	}
	return nil
}

func indexed(options []option) []huh.Option[int] {
	built := make([]huh.Option[int], len(options))
	for at, o := range options {
		built[at] = huh.NewOption(o.key, at)
	}
	return built
}

func (p *Prompter) screen(theme huh.Theme, keys *huh.KeyMap, groups ...*huh.Group) *screen {
	s := newScreen(theme, keys, p.width(), groups...)
	s.styles = p.styles
	s.padded = p.coloured
	s.asksBackground = p.coloured() && !p.backgroundKnown
	s.learnBackground = p.learnBackground
	return s
}

func (p *Prompter) programOptions(in io.Reader, out io.Writer) []tea.ProgramOption {
	cols, rows := p.size()
	return []tea.ProgramOption{
		tea.WithInput(in),
		tea.WithOutput(out),
		tea.WithEnvironment(p.environ),
		tea.WithColorProfile(max(p.profile, colorprofile.ASCII)),
		tea.WithWindowSize(cols, rows),
		tea.WithoutSignalHandler(),
	}
}

func (p *Prompter) run(q string, s *screen) error {
	program := tea.NewProgram(s, p.programOptions(p.in, p.out)...)
	caught := quitOnSignal(program.Quit)
	_, err := program.Run()
	sig := caught()
	switch {
	case sig != nil || s.form.State == huh.StateAborted || errors.Is(err, tea.ErrInterrupted):
		return p.cancelled(sig)
	case err != nil:
		return fmt.Errorf("ask %q: %w", q, err)
	case s.form.State != huh.StateCompleted:
		return doctor.ErrCancelled
	}
	return nil
}

func (p *Prompter) learnBackground(dark bool) {
	if p.backgroundKnown {
		return
	}
	p.dark = dark
	p.backgroundKnown = true
}

func (p *Prompter) print(s string) {
	profile := p.profile
	if !p.coloured() {
		profile = colorprofile.NoTTY
	}
	_, _ = (&colorprofile.Writer{Forward: p.out, Profile: profile}).WriteString(s)
}

func (p *Prompter) settle(label, answer string) {
	st := p.styles()
	room := max(p.width()-lipgloss.Width(label)-5, minAnswer)
	line := st.done.Render("✓") + " " + label
	if answer != "" {
		line += "  " + st.answer.Render(shorten(answer, room))
	}
	if lipgloss.Width(line) >= p.width() {
		line = lipgloss.Wrap(line, p.width()-1, "")
	}
	p.print(line + "\n")
}

func (p *Prompter) size() (cols, rows int) {
	cols, rows, err := p.term.Size()
	if err != nil || cols < 2 || rows < 1 {
		return fallbackColumns, fallbackRows
	}
	return cols, rows
}

func (p *Prompter) width() int {
	cols, _ := p.size()
	return cols
}
