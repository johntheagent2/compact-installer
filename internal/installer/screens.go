package installer

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/johntheagent2/compact-installer/internal/catalog"
	"github.com/johntheagent2/compact-installer/internal/claudesetup"
)

var (
	cyan    = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	white   = lipgloss.NewStyle().Foreground(lipgloss.Color("15"))
	gray    = lipgloss.NewStyle().Foreground(lipgloss.Color("7"))
	dim     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	yellow  = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	green   = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	red     = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	bright  = lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true)
	nothing = lipgloss.NewStyle()
)

func header(step string) string {
	return bright.Render(" COMPACT INSTALLER") + "\n" + white.Render(" "+step) + "\n" + dim.Render(strings.Repeat("-", 72)) + "\n"
}

// finishable lets the test terminal know when to stop feeding keys.
type finishable interface{ Finished() bool }

func isKey(msg tea.KeyMsg, names ...string) bool {
	s := msg.String()
	for _, n := range names {
		if s == n {
			return true
		}
	}
	return false
}

func letter(msg tea.KeyMsg) string {
	if msg.Type == tea.KeyRunes && len(msg.Runes) == 1 {
		return strings.ToLower(string(msg.Runes))
	}
	return ""
}

func isSpace(msg tea.KeyMsg) bool { return msg.Type == tea.KeySpace || msg.String() == " " }

// ---- disk screen ----

type diskScreen struct {
	disks    []Disk
	notice   string
	pos      int
	done     bool
	Chosen   string // chosen root; empty when cancelled
	Canceled bool
}

func newDiskScreen(disks []Disk, notice string) *diskScreen {
	s := &diskScreen{disks: disks, notice: notice}
	for i, d := range disks {
		if strings.EqualFold(d.Root, `C:\`) {
			s.pos = i
		}
	}
	return s
}

func (s *diskScreen) Finished() bool { return s.done }
func (s *diskScreen) Init() tea.Cmd  { return nil }
func (s *diskScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	n := len(s.disks)
	switch {
	case isKey(k, "ctrl+c"):
		return s, tea.Interrupt
	case isKey(k, "up"):
		s.pos = (s.pos + n - 1) % n
	case isKey(k, "down"):
		s.pos = (s.pos + 1) % n
	case isKey(k, "enter"):
		s.Chosen, s.done = s.disks[s.pos].Root, true
		return s, tea.Quit
	case isKey(k, "esc"):
		s.Canceled, s.done = true, true
		return s, tea.Quit
	}
	return s, nil
}

func (s *diskScreen) View() string {
	var b strings.Builder
	b.WriteString(header("STEP 1 / 3   Choose installation disk"))
	if s.notice != "" {
		b.WriteString(yellow.Render(s.notice) + "\n")
	}
	for i, d := range s.disks {
		cursor, style := " ", gray
		if i == s.pos {
			cursor, style = ">", cyan
		}
		target := d.Root + "Apps"
		if strings.EqualFold(d.Root, `C:\`) {
			target = "App defaults"
		}
		b.WriteString(style.Render(fmt.Sprintf("%s %s %s | %.1f GB free | %s", cursor, d.Root, d.Label, float64(d.FreeBytes)/(1<<30), target)) + "\n")
	}
	b.WriteString("\nUp/Down Move | Enter Choose | Esc Cancel\n")
	return b.String()
}

// ---- app selection screen ----

type appScreen struct {
	apps   []*catalog.App
	disk   string
	notice string
	pos    int
	done   bool
	Back   bool // Esc
}

func (s *appScreen) Finished() bool { return s.done }
func (s *appScreen) Init() tea.Cmd  { return nil }
func (s *appScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	s.notice = ""
	n := len(s.apps)
	switch {
	case isKey(k, "ctrl+c"):
		return s, tea.Interrupt
	case isKey(k, "up"):
		s.pos = (s.pos + n - 1) % n
	case isKey(k, "down"):
		s.pos = (s.pos + 1) % n
	case isSpace(k):
		s.apps[s.pos].Selected = !s.apps[s.pos].Selected
	case letter(k) == "a":
		for _, a := range s.apps {
			a.Selected = true
		}
	case letter(k) == "d":
		for _, a := range s.apps {
			a.Selected = false
		}
	case isKey(k, "esc"):
		s.Back, s.done = true, true
		return s, tea.Quit
	case isKey(k, "enter"):
		if len(selectedApps(s.apps)) == 0 {
			s.notice = "Select at least one app, or press Esc to cancel."
			return s, nil
		}
		s.done = true
		return s, tea.Quit
	}
	return s, nil
}

func selectedApps(apps []*catalog.App) []*catalog.App {
	var out []*catalog.App
	for _, a := range apps {
		if a.Selected {
			out = append(out, a)
		}
	}
	return out
}

func appTarget(a *catalog.App) string {
	if a.Location != "" {
		return a.Location
	}
	return "App default location"
}

func (s *appScreen) View() string {
	var b strings.Builder
	b.WriteString(header("STEP 2 / 3   Choose your apps"))
	b.WriteString(cyan.Render(fmt.Sprintf("Disk: %s | Selected: %d", s.disk, len(selectedApps(s.apps)))) + "\n\n")
	for i, a := range s.apps {
		cursor, mark, style := " ", " ", gray
		if i == s.pos {
			cursor, style = ">", cyan
		}
		if a.Selected {
			mark = "x"
		}
		b.WriteString(style.Render(fmt.Sprintf("%s [%s] %-12s %s", cursor, mark, a.Name, a.Description)) + "\n")
		b.WriteString(dim.Render("      "+appTarget(a)) + "\n")
	}
	b.WriteString("\nUp/Down: move | Space: toggle | A: select all | D: deselect all\n")
	b.WriteString("Enter: review | Esc: back to disks\n")
	if s.notice != "" {
		b.WriteString(yellow.Render(s.notice) + "\n")
	}
	return b.String()
}

// ---- skill selection screen ----

type skillRow struct {
	source string
	skill  *claudesetup.Skill
}

type skillScreen struct {
	rows []skillRow
	pos  int
	done bool
	Back bool
}

func newSkillScreen(groups []*claudesetup.SkillSource) *skillScreen {
	s := &skillScreen{}
	for _, g := range groups {
		for _, sk := range g.Skills {
			s.rows = append(s.rows, skillRow{g.Source, sk})
		}
	}
	return s
}

func (s *skillScreen) Finished() bool { return s.done }
func (s *skillScreen) Init() tea.Cmd  { return nil }
func (s *skillScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	n := len(s.rows)
	switch {
	case isKey(k, "ctrl+c"):
		return s, tea.Interrupt
	case isKey(k, "up"):
		s.pos = (s.pos + n - 1) % n
	case isKey(k, "down"):
		s.pos = (s.pos + 1) % n
	case isSpace(k):
		s.rows[s.pos].skill.Selected = !s.rows[s.pos].skill.Selected
	case letter(k) == "a":
		for _, r := range s.rows {
			r.skill.Selected = true
		}
	case letter(k) == "d":
		for _, r := range s.rows {
			r.skill.Selected = false
		}
	case isKey(k, "esc"):
		s.Back, s.done = true, true
		return s, tea.Quit
	case isKey(k, "enter"):
		s.done = true
		return s, tea.Quit
	}
	return s, nil
}

func (s *skillScreen) View() string {
	var b strings.Builder
	b.WriteString(header("STEP 2b / 3   Choose Claude skills"))
	count := 0
	for _, r := range s.rows {
		if r.skill.Selected {
			count++
		}
	}
	b.WriteString(cyan.Render(fmt.Sprintf("Selected: %d of %d", count, len(s.rows))) + "\n\n")
	last := ""
	for i, r := range s.rows {
		if r.source != last {
			last = r.source
			b.WriteString(white.Render("  "+last) + "\n")
		}
		cursor, mark, style := " ", " ", gray
		if i == s.pos {
			cursor, style = ">", cyan
		}
		if r.skill.Selected {
			mark = "x"
		}
		b.WriteString(style.Render(fmt.Sprintf("  %s [%s] %s", cursor, mark, r.skill.Name)) + "\n")
	}
	b.WriteString("\n" + dim.Render(s.rows[s.pos].skill.Description) + "\n\n")
	b.WriteString("Up/Down: move | Space: toggle | A: select all | D: deselect all\n")
	b.WriteString("Enter: continue | Esc: back to apps\n")
	return b.String()
}

// ---- review screen ----

type reviewScreen struct {
	selected []*catalog.App
	all      []*catalog.App
	done     bool
	Action   ReviewAction
}

// ReviewAction is what the user chose on the review screen.
type ReviewAction string

const (
	ActionDry    ReviewAction = "dry"
	ActionBack   ReviewAction = "back" // Esc
	ActionChange ReviewAction = "change"
)

func (s *reviewScreen) Finished() bool { return s.done }
func (s *reviewScreen) Init() tea.Cmd  { return nil }
func (s *reviewScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	switch {
	case isKey(k, "ctrl+c"):
		return s, tea.Interrupt
	case isKey(k, "enter") || letter(k) == "d":
		s.Action = ActionDry
	case isKey(k, "esc"):
		s.Action = ActionBack
	default:
		s.Action = ActionChange
	}
	s.done = true
	return s, tea.Quit
}

func (s *reviewScreen) View() string {
	var b strings.Builder
	b.WriteString(header("STEP 3 / 3   Review installation"))
	for _, a := range s.selected {
		b.WriteString(white.Render(fmt.Sprintf("  %s: %s", a.Name, appTarget(a))) + "\n")
	}
	for _, a := range s.selected {
		if a.Requires == "" {
			continue
		}
		for _, r := range s.all {
			if r.ID == a.Requires && !r.Selected {
				b.WriteString(yellow.Render(fmt.Sprintf("  %s: App default location - added for %s unless already installed", r.Name, a.Name)) + "\n")
				break
			}
		}
	}
	b.WriteString("\nExisting apps will be skipped. Windows may ask for permission.\n")
	b.WriteString("Continuing accepts the selected app licenses and WinGet source terms.\n")
	b.WriteString("Dry run checks packages without running app installers.\n\n")
	b.WriteString("> Dry run: Enter or D | Esc: back to disks | Other: change selection\n")
	return b.String()
}

// ---- single key prompt ----

type keyScreen struct {
	text string
	done bool
	Key  string // lower-case letter, or the key name
}

func (s *keyScreen) Finished() bool { return s.done }
func (s *keyScreen) Init() tea.Cmd  { return nil }
func (s *keyScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	if isKey(k, "ctrl+c") {
		return s, tea.Interrupt
	}
	s.Key = letter(k)
	if s.Key == "" {
		s.Key = k.String()
	}
	s.done = true
	return s, tea.Quit
}

func (s *keyScreen) View() string { return s.text }
