package installer

import (
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"

	"github.com/johntheagent2/compact-installer/internal/ui"
)

// Live describes the live area shown while a step's work runs.
type Live struct {
	Tag    string // when set, the area starts with an in-progress tag of this name
	Label  string // what is happening, for example the app's name
	Detail string // grey text after the label
	Done   int    // finished apps, shown with Total as a bar when Total > 0
	Total  int
}

// TeaTerminal runs screens as inline Bubble Tea programs, so each step stays in the history.
type TeaTerminal struct {
	in       io.Reader
	out      io.Writer
	renderer *lipgloss.Renderer
}

// NewTeaTerminal builds the real terminal. It asks the terminal about its colours up front, before
// any program owns the input.
func NewTeaTerminal(in io.Reader, out io.Writer) *TeaTerminal {
	r := lipgloss.NewRenderer(out)
	r.HasDarkBackground()
	return &TeaTerminal{in: in, out: out, renderer: r}
}

func (t *TeaTerminal) Renderer() *lipgloss.Renderer { return t.renderer }

// Size is the window size, or 80x24 when it cannot be read.
func (t *TeaTerminal) Size() (int, int) {
	if f, ok := t.out.(*os.File); ok {
		if w, h, err := term.GetSize(f.Fd()); err == nil && w > 0 && h > 0 {
			return w, h
		}
	}
	return 80, 24
}

func (t *TeaTerminal) RunScreen(m tea.Model) (tea.Model, error) {
	return tea.NewProgram(m, tea.WithInput(t.in), tea.WithOutput(t.out)).Run()
}

// RunStep shows a spinner and label in an inline Bubble Tea program until work returns.
func (t *TeaTerminal) RunStep(live Live, work func()) error {
	w, _ := t.Size()
	m := &stepModel{live: live, work: work, theme: ui.New(t.renderer), width: w}
	_, err := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(t.out)).Run()
	return err
}

type stepDone struct{}
type stepTick struct{}

type stepModel struct {
	live  Live
	work  func()
	theme *ui.Theme
	width int
	frame int
	done  bool
}

func (m *stepModel) Init() tea.Cmd {
	return tea.Batch(func() tea.Msg { m.work(); return stepDone{} }, m.tick())
}

func (m *stepModel) tick() tea.Cmd {
	return tea.Tick(90*time.Millisecond, func(time.Time) tea.Msg { return stepTick{} })
}

func (m *stepModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case stepDone:
		m.done = true
		return m, tea.Quit
	case stepTick:
		m.frame = (m.frame + 1) % len(ui.Spinner)
		return m, m.tick()
	case tea.WindowSizeMsg:
		m.width = msg.Width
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
	return liveView(m.theme, m.live, m.width, ui.Spinner[m.frame])
}

// liveView is the live area: the spinner line and, for installation, the bar.
func liveView(th *ui.Theme, l Live, width int, spin string) string {
	text := th.Teal(spin) + " " + l.Label
	if l.Detail != "" && !ui.Narrow(width) {
		if l.Tag != "" {
			text += " " + th.Grey(ui.Dot+" "+l.Detail)
		} else {
			text += "  " + th.Grey(l.Detail)
		}
	}
	var b strings.Builder
	if l.Tag != "" {
		b.WriteString(th.Line(ui.Active, l.Tag, text))
	} else {
		b.WriteString(ui.Body(text))
	}
	if l.Total > 0 {
		b.WriteString("\n" + th.Bar(l.Done, l.Total, width))
	}
	return b.String()
}
