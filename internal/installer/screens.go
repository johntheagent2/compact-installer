package installer

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/johntheagent2/compact-installer/internal/catalog"
	"github.com/johntheagent2/compact-installer/internal/claudesetup"
	"github.com/johntheagent2/compact-installer/internal/ui"
)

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

// frame is what every screen knows about the window and the look.
type frame struct {
	th            *ui.Theme
	width, height int
}

// resize keeps the window size current; it reports whether msg was a size message.
func (f *frame) resize(msg tea.Msg) bool {
	ws, ok := msg.(tea.WindowSizeMsg)
	if ok {
		f.width, f.height = ws.Width, ws.Height
	}
	return ok
}

// listRoom is how many list rows fit once fixed lines are taken off. One line stays free so
// the view is never as tall as the window.
func (f *frame) listRoom(fixed int) int {
	if r := f.height - fixed - 1; r > 3 {
		return r
	}
	return 3
}

// ---- disk screen ----

type diskScreen struct {
	frame
	disks    []Disk
	notice   string
	pos      int
	done     bool
	Chosen   string // chosen root; empty when cancelled
	Canceled bool
}

func newDiskScreen(f frame, disks []Disk, notice string) *diskScreen {
	s := &diskScreen{frame: f, disks: disks, notice: notice}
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
	if s.resize(msg) {
		return s, nil
	}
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
	th := s.th
	if s.done {
		if s.Canceled {
			return ""
		}
		d := s.disks[s.pos]
		return th.Line(ui.Done, "disk", d.Root+"  "+d.Label)
	}
	labelW := 0
	for _, d := range s.disks {
		if len(d.Label) > labelW {
			labelW = len(d.Label)
		}
	}
	narrow := ui.Narrow(s.width)
	var b strings.Builder
	b.WriteString(th.Line(ui.Active, "disk", th.Bold("Where should new apps go?")) + "\n\n")
	if s.notice != "" {
		for _, l := range ui.Wrap(s.notice, ui.Room(s.width), 3) {
			b.WriteString(ui.Body(th.Yellow(l)) + "\n")
		}
		b.WriteString("\n")
	}
	room := s.listRoom(8)
	start, end := ui.Window(len(s.disks), s.pos, room, 0)
	for i := start; i < end; i++ {
		d := s.disks[i]
		root := d.Root
		if i == s.pos {
			root = th.Bold(root)
		}
		row := root + "  " + ui.Pad(d.Label, labelW)
		if !narrow {
			meaning := d.Root + `Apps\<app>`
			if strings.EqualFold(d.Root, `C:\`) {
				meaning = "app default locations"
			}
			row += "   " + th.Grey(fmt.Sprintf("%5.1f GB free %s %s", float64(d.FreeBytes)/(1<<30), ui.Dot, meaning))
		}
		b.WriteString(th.Row(i == s.pos, ui.Fit(row, ui.Room(s.width))) + "\n")
	}
	b.WriteString("\n" + ui.Body(th.Grey("Removable and network drives are not listed.")) + "\n\n")
	b.WriteString(th.Hint(ui.SymMoveKeys+" move", "enter choose", "esc cancel"))
	return b.String()
}

// ---- app selection screen ----

type appScreen struct {
	frame
	apps   []*catalog.App
	notice string
	pos    int
	top    int
	done   bool
	Back   bool // Esc
}

func (s *appScreen) Finished() bool { return s.done }
func (s *appScreen) Init() tea.Cmd  { return nil }
func (s *appScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if s.resize(msg) {
		return s, nil
	}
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

// appTarget is where an app goes, in plain text.
func appTarget(a *catalog.App) string {
	if a.Location != "" {
		return a.Location
	}
	return "app default location"
}

// requiredExtras names the apps that selected apps need and that are not selected themselves.
func requiredExtras(all []*catalog.App) []string {
	var out []string
	for _, a := range selectedApps(all) {
		if a.Requires == "" {
			continue
		}
		for _, r := range all {
			if r.ID == a.Requires && !r.Selected && !contains(out, r.Name) {
				out = append(out, r.Name)
			}
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (s *appScreen) View() string {
	th := s.th
	chosen := selectedApps(s.apps)
	if s.done {
		if s.Back {
			return ""
		}
		var names []string
		for _, a := range chosen {
			names = append(names, a.Name)
		}
		extra := ""
		if e := requiredExtras(s.apps); len(e) > 0 {
			extra = " + " + strings.Join(e, ", ")
		}
		list := ui.Fit(strings.Join(names, ", "), ui.Room(s.width)-len(extra))
		if extra != "" {
			list += th.Grey(extra)
		}
		return th.Line(ui.Done, "apps", list)
	}
	nameW := 0
	for _, a := range s.apps {
		if len(a.Name) > nameW {
			nameW = len(a.Name)
		}
	}
	narrow := ui.Narrow(s.width)
	var b strings.Builder
	b.WriteString(th.Line(ui.Active, "apps", th.Bold("Choose what to install")+th.Grey(fmt.Sprintf(" %s %d of %d", ui.Dot, len(chosen), len(s.apps)))) + "\n\n")
	room := s.listRoom(6)
	var start, end int
	start, end = ui.Window(len(s.apps), s.pos, room, s.top)
	s.top = start
	for i := start; i < end; i++ {
		a := s.apps[i]
		mark := th.Grey(ui.SymOff)
		if a.Selected {
			mark = th.Green(ui.SymOn)
		}
		name := a.Name
		if i == s.pos {
			name = th.Bold(name)
		}
		row := mark + " " + name
		if !narrow {
			row += strings.Repeat(" ", nameW-len(a.Name)) + "  " + th.Grey(a.Description)
		}
		b.WriteString(th.Row(i == s.pos, ui.Fit(row, ui.Room(s.width))) + "\n")
	}
	b.WriteString("\n")
	if s.notice != "" {
		b.WriteString(ui.Body(th.Yellow(ui.Fit(s.notice, ui.Room(s.width)))))
	} else if cur := s.apps[s.pos]; cur.Location != "" {
		b.WriteString(ui.Body(ui.Fit(th.Grey("to ")+cur.Location, ui.Room(s.width))))
	} else {
		b.WriteString(ui.Body(th.Grey("app default location")))
	}
	b.WriteString("\n\n" + th.Hint(ui.SymMoveKeys+" move", "space toggle", "a all", "d none", "enter review", "esc back"))
	return b.String()
}

// ---- skill selection screen ----

type skillRow struct {
	source string
	skill  *claudesetup.Skill
}

type skillScreen struct {
	frame
	rows []skillRow
	pos  int
	top  int
	done bool
	Back bool
}

func newSkillScreen(f frame, groups []*claudesetup.SkillSource) *skillScreen {
	s := &skillScreen{frame: f}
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
	if s.resize(msg) {
		return s, nil
	}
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

func (s *skillScreen) count() int {
	n := 0
	for _, r := range s.rows {
		if r.skill.Selected {
			n++
		}
	}
	return n
}

func (s *skillScreen) View() string {
	th := s.th
	if s.done {
		if s.Back {
			return ""
		}
		return th.Line(ui.Done, "skills", fmt.Sprintf("%d selected", s.count()))
	}
	// Flatten into display lines: a grey header before each source, then its skills.
	type line struct {
		text string
		row  int // index into rows, or -1 for a header
	}
	var lines []line
	cursorLine := 0
	last := ""
	nameW := 0
	for _, r := range s.rows {
		if len(r.skill.Name) > nameW {
			nameW = len(r.skill.Name)
		}
	}
	for i, r := range s.rows {
		if r.source != last {
			last = r.source
			lines = append(lines, line{ui.Body(th.Grey(r.source)), -1})
		}
		mark := th.Grey(ui.SymOff)
		if r.skill.Selected {
			mark = th.Green(ui.SymOn)
		}
		name := r.skill.Name
		if i == s.pos {
			name = th.Bold(name)
			cursorLine = len(lines)
		}
		lines = append(lines, line{th.Row(i == s.pos, ui.Fit(mark+" "+name, ui.Room(s.width))), i})
	}
	var b strings.Builder
	b.WriteString(th.Line(ui.Active, "skills", th.Bold("Claude Code skills")+th.Grey(fmt.Sprintf(" %s %d of %d", ui.Dot, s.count(), len(s.rows)))) + "\n\n")
	room := s.listRoom(8)
	start, end := ui.Window(len(lines), cursorLine, room, s.top)
	s.top = start
	for _, l := range lines[start:end] {
		b.WriteString(l.text + "\n")
	}
	b.WriteString("\n")
	desc := ui.Wrap(s.rows[s.pos].skill.Description, ui.Room(s.width), 2)
	for len(desc) < 2 {
		desc = append(desc, "")
	}
	for _, d := range desc {
		b.WriteString(ui.Body(th.Grey(d)) + "\n")
	}
	b.WriteString("\n" + th.Hint(ui.SymMoveKeys+" move", "space toggle", "a all", "d none", "enter continue", "esc back"))
	return b.String()
}

// ---- review screen ----

type reviewScreen struct {
	frame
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
	if s.resize(msg) {
		return s, nil
	}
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

// rows lists the selected apps and the apps added for them, in the order they will run.
func (s *reviewScreen) rows() []*catalog.App {
	out := append([]*catalog.App(nil), s.selected...)
	for _, a := range s.selected {
		if a.Requires == "" {
			continue
		}
		for _, r := range s.all {
			if r.ID == a.Requires && !r.Selected && !hasApp(out, r.ID) {
				out = append(out, r)
				break
			}
		}
	}
	return out
}

func (s *reviewScreen) View() string {
	th := s.th
	rows := s.rows()
	if s.done {
		if s.Action != ActionDry {
			return ""
		}
		return th.Line(ui.Done, "review", ui.Count(len(rows), "app"))
	}
	nameW := 0
	for _, a := range rows {
		if len(a.Name) > nameW {
			nameW = len(a.Name)
		}
	}
	narrow := ui.Narrow(s.width)
	var b strings.Builder
	b.WriteString(th.Line(ui.Active, "review", th.Bold("Ready for a dry run")) + "\n\n")
	for _, a := range rows {
		dest := th.Grey(appTarget(a))
		if a.Location != "" {
			dest = a.Location
		}
		line := ui.Pad(a.Name, nameW) + "  " + dest
		if !narrow {
			if a.Version != "" || a.Architecture != "" {
				line += th.Grey(" " + ui.Dot + " " + strings.TrimSpace(a.Version+" "+a.Architecture))
			}
			if !a.Selected {
				line += th.Grey(" " + ui.Dot + " added for " + addedFor(s.selected, a))
			}
		}
		b.WriteString(ui.Body(ui.Fit(line, ui.Room(s.width))) + "\n")
	}
	b.WriteString("\n")
	for _, n := range []string{"Existing apps are skipped. Windows may ask for permission.", "Continuing accepts the app licenses and WinGet source terms."} {
		for _, l := range ui.Wrap(n, ui.Room(s.width), 3) {
			b.WriteString(ui.Body(th.Grey(l)) + "\n")
		}
	}
	b.WriteString("\n" + th.Hint("enter dry run", "esc back to disks", "any other key change apps"))
	return b.String()
}

func addedFor(selected []*catalog.App, req *catalog.App) string {
	for _, a := range selected {
		if a.Requires == req.ID {
			return a.Name
		}
	}
	return ""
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
