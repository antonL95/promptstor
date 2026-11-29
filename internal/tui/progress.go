package tui

import (
	"errors"
	"os"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/antonL95/promptstor/internal/doctor"
)

type task struct {
	done     chan struct{}
	err      error
	panicked any
}

func (t *task) start(run func() error) {
	go func() {
		defer close(t.done)
		defer func() { t.panicked = recover() }()
		t.err = run()
	}()
}

func (t *task) result() error {
	<-t.done
	t.repanic()
	return t.err
}

func (t *task) repanic() {
	select {
	case <-t.done:
		if t.panicked != nil {
			panic(t.panicked)
		}
	default:
	}
}

type taskDone struct{}

type progressScreen struct {
	spinner     spinner.Model
	title       string
	cancellable bool
	done        <-chan struct{}
	over        bool
	cancelled   bool
}

func (s *progressScreen) Init() tea.Cmd {
	return tea.Batch(s.spinner.Tick, func() tea.Msg {
		<-s.done
		return taskDone{}
	})
}

func (s *progressScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case taskDone:
		s.over = true
		return s, tea.Quit
	case tea.KeyPressMsg:
		if press := m.String(); s.cancellable && (press == "ctrl+c" || press == "esc") {
			s.over, s.cancelled = true, true
			return s, tea.Quit
		}
		return s, nil
	}
	var cmd tea.Cmd
	s.spinner, cmd = s.spinner.Update(msg)
	return s, cmd
}

func (s *progressScreen) View() tea.View {
	if s.over {
		return tea.NewView("")
	}
	line := s.spinner.View() + s.title
	view := tea.NewView(line)
	view.DisableBracketedPasteMode = true
	if !s.cancellable {
		view.Cursor = tea.NewCursor(lipgloss.Width(line), 0)
	}
	return view
}

func (p *Prompter) Progress(title string, cancellable bool, run func() error) error {
	work := &task{done: make(chan struct{})}
	frames := spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(lipgloss.NewStyle().Foreground(p.styles().fuchsia)))
	s := &progressScreen{
		spinner:     frames,
		title:       shorten(title, p.width()-lipgloss.Width(frames.View())-1),
		cancellable: cancellable,
		done:        work.done,
	}
	cols, rows := p.size()
	options := []tea.ProgramOption{
		tea.WithOutput(withoutTerminalRequests(p.out)),
		tea.WithEnvironment(p.environ),
		tea.WithColorProfile(max(p.profile, colorprofile.ASCII)),
		tea.WithWindowSize(cols, rows),
		tea.WithoutSignalHandler(),
	}
	if cancellable {
		options = append(options, tea.WithInput(p.in))
	} else {
		options = append(options, tea.WithInput(nil))
	}
	program := tea.NewProgram(s, options...)
	caught := func() os.Signal { return nil }
	if cancellable {
		caught = quitOnSignal(program.Quit)
	}
	work.start(run)
	_, shown := program.Run()
	if sig := caught(); cancellable && (sig != nil || s.cancelled || errors.Is(shown, tea.ErrInterrupted)) {
		work.repanic()
		return p.cancelled(sig)
	}
	if err := work.result(); err != nil {
		return err
	}
	p.settle(title, "")
	return nil
}

func (p *Prompter) cancelled(sig os.Signal) error {
	if sig != nil && sig != os.Interrupt {
		return doctor.Signalled{Signal: sig}
	}
	p.print(p.styles().gray.Render("cancelled") + "\n")
	return doctor.ErrCancelled
}
