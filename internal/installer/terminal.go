package installer

import (
	"io"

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
