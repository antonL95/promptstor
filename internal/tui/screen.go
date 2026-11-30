package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	setFilterHelp   = "set filter"
	clearFilterHelp = "clear filter"
	minBarColumns   = 30
	chipRows        = 3
	minFormRows     = 5
)

type screen struct {
	form    *huh.Form
	keys    *huh.KeyMap
	styles  func() styles
	padded  func() bool
	chips   []chip
	options []option
	columns int

	tally      func() string
	ticked     func(at int) bool
	selectsAll bool
	staged     *bool
	reselect   func()
	details    func() []string
	detailRows int
	header     func() string
	hideHelp   bool

	asksBackground  bool
	learnBackground func(dark bool)
}

func newScreen(theme huh.Theme, keys *huh.KeyMap, columns int, groups ...*huh.Group) *screen {
	keys.Quit.SetKeys("ctrl+c", "esc")
	form := huh.NewForm(groups...).WithTheme(theme).WithKeyMap(keys).WithShowHelp(false).WithWidth(columns)
	form.SubmitCmd = tea.Quit
	form.CancelCmd = tea.Interrupt
	return &screen{form: form, keys: keys, columns: columns}
}

func (s *screen) Init() tea.Cmd {
	if s.asksBackground {
		return tea.Batch(tea.RequestBackgroundColor, s.form.Init())
	}
	return s.form.Init()
}

func (s *screen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.BackgroundColorMsg:
		s.learnBackground(m.IsDark())
	case tea.WindowSizeMsg:
		m.Height = max(m.Height-chipRows-s.detailRows, minFormRows)
		msg = m
	case tea.KeyPressMsg:
		if m.String() == "esc" && s.filtered() {
			return s, s.clearFilter(m)
		}
		if m.String() == "a" && s.selectsAll && !s.typingFilter() {
			msg = tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}
		}
		if want, answers := yesNoKey(m.String()); answers && s.staged != nil {
			if *s.staged == want {
				return s, nil
			}
			msg = tea.KeyPressMsg{Code: tea.KeyLeft}
		}
	}
	_, cmd := s.form.Update(msg)
	return s, cmd
}

func yesNoKey(press string) (yes, answers bool) {
	switch press {
	case "y", "Y":
		return true, true
	case "n", "N":
		return false, true
	}
	return false, false
}

func (s *screen) clearFilter(press tea.KeyPressMsg) tea.Cmd {
	quit := s.keys.Quit.Keys()
	s.keys.Quit.SetKeys("ctrl+c")
	defer s.keys.Quit.SetKeys(quit...)
	var cmds []tea.Cmd
	for range 2 {
		if s.filtered() {
			_, cmd := s.form.Update(press)
			cmds = append(cmds, cmd)
		}
	}
	if s.reselect != nil {
		s.reselect()
	}
	return tea.Batch(cmds...)
}

func (s *screen) filtered() bool {
	return s.bound(setFilterHelp) || s.bound(clearFilterHelp)
}

func (s *screen) typingFilter() bool { return s.bound(setFilterHelp) }

func (s *screen) bound(help string) bool {
	return slices.ContainsFunc(s.form.GetFocusedField().KeyBinds(), func(binding key.Binding) bool {
		return binding.Help().Desc == help && binding.Enabled()
	})
}

func (s *screen) View() tea.View {
	if s.form.State != huh.StateNormal {
		return tea.NewView("")
	}
	st := s.styles()
	var parts []string
	if s.header != nil {
		parts = append(parts, s.header())
	}
	parts = append(parts, s.decorate(st, s.form.View()))
	if s.details != nil {
		if lines := s.details(); len(lines) > 0 {
			parts = append(parts, strings.Join(lines, "\n"))
		}
	}
	if !s.hideHelp {
		parts = append(parts, helpLine(st, s.padded(), s.currentChips()))
	}
	return tea.NewView(strings.Join(parts, "\n\n"))
}

func (s *screen) currentChips() []chip {
	if !s.filtered() {
		return s.chips
	}
	clearing := chip{"esc", clearFilterHelp}
	if s.typingFilter() {
		enter := "choose"
		if s.selectsAll {
			enter = setFilterHelp
		}
		return []chip{{"enter", enter}, clearing}
	}
	chips := slices.Clone(s.chips)
	for at := range chips {
		if chips[at].key == clearing.key {
			chips[at] = clearing
		}
	}
	return chips
}

func (s *screen) decorate(st styles, view string) string {
	lines := strings.Split(view, "\n")
	width := s.barColumns()
	for at, line := range lines {
		plain := ansi.Strip(line)
		if strings.HasPrefix(plain, cursorMark) && len(s.options) > 0 {
			text := strings.TrimRight(s.followTick(plain, unstyled), " ")
			lines[at] = st.bar.Render(text + strings.Repeat(" ", max(width-lipgloss.Width(text), 0)))
			continue
		}
		gray := func(detail string) string { return st.gray.Render(detail) }
		lines[at] = strings.TrimRight(s.dimDetail(st, s.followTick(line, gray)), " ")
	}
	if s.tally != nil {
		lines[0] += "  " + st.gray.Render(s.tally())
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n ")
}

func unstyled(text string) string { return text }

func (s *screen) followTick(line string, style func(string) string) string {
	for at, o := range s.options {
		if o.live == nil || !strings.ContainsRune(line, o.live.marker) {
			continue
		}
		detail := o.live.unticked
		if s.ticked(at) {
			detail = o.live.ticked
		}
		return strings.Replace(line, string(o.live.marker), style(detail), 1)
	}
	return line
}

func (s *screen) dimDetail(st styles, line string) string {
	for _, o := range s.options {
		if o.shownDetail == "" {
			continue
		}
		shown := strings.TrimRight(o.key, " ")
		if strings.HasSuffix(shown, o.shownDetail) && strings.Contains(line, shown) {
			return strings.Replace(line, shown, strings.TrimSuffix(shown, o.shownDetail)+st.gray.Render(o.shownDetail), 1)
		}
	}
	return line
}

func (s *screen) barColumns() int {
	widest := 0
	for _, o := range s.options {
		widest = max(widest, o.columns())
	}
	return min(max(widest+multiMarks, minBarColumns), max(s.columns-1, 1))
}
