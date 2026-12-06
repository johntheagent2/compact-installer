package installer

import (
	"io"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// TeaTerminal runs screens as inline Bubble Tea programs, so each step stays in the history.
type TeaTerminal struct {
	In  io.Reader
	Out io.Writer
}

func (t TeaTerminal) RunScreen(m tea.Model) (tea.Model, error) {
	return tea.NewProgram(m, tea.WithInput(t.In), tea.WithOutput(t.Out)).Run()
}

// RunStep shows a spinner and label in an inline Bubble Tea program until work returns.
func (t TeaTerminal) RunStep(label string, work func()) error {
	_, err := tea.NewProgram(&stepModel{label: label, work: work}, tea.WithInput(nil), tea.WithOutput(t.Out)).Run()
	return err
}

type stepDone struct{}
type stepTick struct{}

var spinnerFrames = []string{"|", "/", "-", "\\"}

type stepModel struct {
	label string
	work  func()
	frame int
	done  bool
}

func (m *stepModel) Init() tea.Cmd {
	return tea.Batch(func() tea.Msg { m.work(); return stepDone{} }, m.tick())
}

func (m *stepModel) tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return stepTick{} })
}

func (m *stepModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case stepDone:
		m.done = true
		return m, tea.Quit
	case stepTick:
		m.frame = (m.frame + 1) % len(spinnerFrames)
		return m, m.tick()
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Interrupt
		}
	}
	return m, nil
}

func (m *stepModel) View() string {
	if m.done {
		return ""
	}
	return cyan.Render(spinnerFrames[m.frame]) + " " + m.label
}
