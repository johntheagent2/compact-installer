// Package ui is the one place that decides how the installer looks: colours, tags, symbols,
// the hint line and the width rules. Screens and progress output use only this package.
package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Symbols are Unicode only; there is no ASCII fallback.
const (
	SymDone     = "✔"
	SymActive   = "▸"
	SymFailed   = "✘"
	SymNeeds    = "!"
	SymSkip     = "↷"
	SymOn       = "◼"
	SymOff      = "◻"
	SymPointer  = "▸"
	SymMoveKeys = "↑↓"
	Dot         = "·"
)

// Spinner is the braille spinner.
var Spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Layout. A tag cell is " <symbol> <name padded to the longest tag> ", and the text after a tag
// starts at column Indent so that everything lines up.
const (
	nameWidth   = len("claude setup")
	tagCells    = 1 + 1 + 1 + nameWidth + 1
	Indent      = 1 + tagCells + 1
	pointerCol  = Indent - 2
	NarrowBelow = 80
)

// Kind is the status a tag shows.
type Kind int

const (
	Done   Kind = iota // finished: grey
	Active             // in progress: dark teal
	OK                 // successful outcome: solid teal
	Failed             // failed: red
	Needs              // needs you: yellow
)

func (k Kind) symbol() string {
	switch k {
	case Active:
		return SymActive
	case Failed:
		return SymFailed
	case Needs:
		return SymNeeds
	}
	return SymDone
}

// Theme renders everything for one terminal.
type Theme struct {
	r *lipgloss.Renderer
}

// New builds the theme for a renderer, which carries the colour profile and whether the
// background is dark or light.
func New(r *lipgloss.Renderer) *Theme { return &Theme{r: r} }

func ac(light, dark string) lipgloss.AdaptiveColor {
	return lipgloss.AdaptiveColor{Light: light, Dark: dark}
}

var (
	cTeal   = ac("#0f766e", "#2dd4bf")
	cGreen  = ac("#1a7f37", "#3fb950")
	cYellow = ac("#9a6700", "#d29922")
	cRed    = ac("#cf222e", "#ff7b72")
	cGrey   = ac("#57606a", "#8b949e")
	cBold   = ac("#1f2328", "#f0f6fc")
	cInk    = ac("#ffffff", "#0d1117") // text on a solid tag
)

func (t *Theme) fg(c lipgloss.TerminalColor) lipgloss.Style { return t.r.NewStyle().Foreground(c) }

// Teal, Green, Yellow, Red and Grey colour text; Bold brightens it.
func (t *Theme) Teal(s string) string   { return t.fg(cTeal).Render(s) }
func (t *Theme) Green(s string) string  { return t.fg(cGreen).Render(s) }
func (t *Theme) Yellow(s string) string { return t.fg(cYellow).Render(s) }
func (t *Theme) Red(s string) string    { return t.fg(cRed).Render(s) }
func (t *Theme) Grey(s string) string   { return t.fg(cGrey).Render(s) }
func (t *Theme) Bold(s string) string   { return t.fg(cBold).Bold(true).Render(s) }

func (t *Theme) tagStyle(k Kind) lipgloss.Style {
	s := t.r.NewStyle()
	switch k {
	case Active:
		return s.Background(ac("#ccfbf1", "#134e4a")).Foreground(ac("#115e59", "#5eead4")).Bold(true)
	case OK:
		return s.Background(cTeal).Foreground(cInk).Bold(true)
	case Failed:
		return s.Background(cRed).Foreground(cInk).Bold(true)
	case Needs:
		return s.Background(cYellow).Foreground(cInk).Bold(true)
	}
	return s.Background(ac("#e6e8eb", "#21262d")).Foreground(cGrey)
}

func pad(s string, n int) string {
	if w := ansi.StringWidth(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}

// Pad right-pads to n cells.
func Pad(s string, n int) string { return pad(s, n) }

// Tag renders the fixed-width coloured tag with its status symbol.
func (t *Theme) Tag(k Kind, name string) string {
	return t.tagStyle(k).Render(" " + k.symbol() + " " + pad(name, nameWidth) + " ")
}

// Line is a tag followed by its text, as it appears in the scrollback.
func (t *Theme) Line(k Kind, name, text string) string {
	return strings.TrimRight(" "+t.Tag(k, name)+" "+text, " ")
}

// Header is the solid teal banner that opens every run.
func (t *Theme) Header(version string) string {
	banner := t.r.NewStyle().Background(cTeal).Foreground(cInk).Bold(true).Render(" compact-installer ")
	return " " + banner + " " + t.Grey("v"+strings.TrimPrefix(version, "v")+" "+Dot+" Windows 11 x64")
}

// Body indents text to the column after the tags.
func Body(s string) string { return strings.Repeat(" ", Indent) + s }

// Row indents a list row: a pointer (or a space) just left of the body column.
func (t *Theme) Row(pointer bool, s string) string {
	p := " "
	if pointer {
		p = t.Teal(SymPointer)
	}
	return strings.Repeat(" ", pointerCol) + p + " " + s
}

// Hint is the grey one-line key hint, parts joined with a dot.
func (t *Theme) Hint(parts ...string) string {
	return " " + t.Grey(strings.Join(parts, " "+Dot+" "))
}

// KeyHint is one entry of a single-key prompt.
type KeyHint struct{ Key, Text string }

// Prompt is the hint line of a single-key prompt: key letters in teal, the rest grey. An empty
// Key means the text is not a key (for example "any other key").
func (t *Theme) Prompt(items ...KeyHint) string {
	var parts []string
	for _, it := range items {
		if it.Key == "" {
			parts = append(parts, t.Grey(it.Text))
		} else {
			parts = append(parts, t.Teal(it.Key)+" "+t.Grey(it.Text))
		}
	}
	return " " + strings.Join(parts, t.Grey(" "+Dot+" "))
}

// Narrow reports whether the window is below 80 columns, where descriptions, grey details and
// per-app times are dropped.
func Narrow(width int) bool { return width < NarrowBelow }

// Room is how many cells remain for text after the tag column.
func Room(width int) int {
	if r := width - Indent - 1; r > 10 {
		return r
	}
	return 10
}

// Fit cuts s (which may hold colour codes) to n cells, with an ellipsis.
func Fit(s string, n int) string {
	if n < 1 {
		n = 1
	}
	if ansi.StringWidth(s) <= n {
		return s
	}
	return ansi.Truncate(s, n, "…")
}

// Wrap wraps text to width cells and keeps at most maxLines lines.
func Wrap(text string, width, maxLines int) []string {
	if width < 10 {
		width = 10
	}
	lines := strings.Split(ansi.Wordwrap(strings.TrimSpace(text), width, ""), "\n")
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = Fit(lines[maxLines-1]+"…", width)
	}
	return lines
}

// Window picks the rows [start, end) of a list of total rows that fit in room lines and keep
// cursor visible, starting from the previous top.
func Window(total, cursor, room, top int) (start, end int) {
	if room < 1 {
		room = 1
	}
	if total <= room {
		return 0, total
	}
	if cursor < top {
		top = cursor
	}
	if cursor >= top+room {
		top = cursor - room + 1
	}
	if top > total-room {
		top = total - room
	}
	if top < 0 {
		top = 0
	}
	return top, top + room
}

// Bar is a progress bar counting finished apps, sized to the window width.
func (t *Theme) Bar(done, total, width int) string {
	size := width - Indent - 2 - len(fmt.Sprintf(" %d/%d", total, total)) - 1
	if size > 40 {
		size = 40
	}
	if size < 8 {
		size = 8
	}
	filled := 0
	if total > 0 {
		filled = size * done / total
	}
	return strings.Repeat(" ", Indent+2) + t.Teal(strings.Repeat("━", filled)) + t.Grey(strings.Repeat("━", size-filled)) + t.Grey(fmt.Sprintf(" %d/%d", done, total))
}

// Elapsed formats a duration as 8s, 1m 02s or 1h 03m.
func Elapsed(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	switch {
	case s >= 3600:
		return fmt.Sprintf("%dh %02dm", s/3600, s%3600/60)
	case s >= 60:
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	}
	return fmt.Sprintf("%ds", s)
}

// Count is "1 file" or "2 files".
func Count(n int, singular string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", singular)
	}
	return fmt.Sprintf("%d %ss", n, singular)
}

// Strip removes colour codes, for plain-text output and tests.
func Strip(s string) string { return ansi.Strip(s) }
