package installer

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/johntheagent2/compact-installer/internal/ui"
)

// failure is a known failure: Short is for the screen, Hint is an optional grey second line, and
// Detail is the full text that goes to the log.
type failure struct{ Short, Hint, Detail string }

func (f *failure) Error() string { return f.Detail }

// firstLine is the first non-empty line of text.
func firstLine(text string) string {
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

func (in *installer) print(lines ...string) {
	for _, l := range lines {
		fmt.Fprintln(in.env.Out, l)
	}
}

func (in *installer) width() int { w, _ := in.env.Terminal.Size(); return w }

func (in *installer) frame() frame {
	w, h := in.env.Terminal.Size()
	return frame{th: in.th, width: w, height: h}
}

func (in *installer) narrow() bool { return ui.Narrow(in.width()) }

// room is how many cells a row may use after the tag column.
func (in *installer) room() int { return ui.Room(in.width()) }

func (in *installer) logPath() string { return ui.Body(in.th.Grey("log ") + in.log.Path) }

// itemRow is one status row under a tag: a symbol, a padded name and text.
func (in *installer) itemRow(symbol, name string, nameW int, text string) string {
	return ui.Body(ui.Fit(symbol+" "+ui.Pad(name, nameW)+text, in.room()))
}

// itemHint is the grey second line of a row, aligned under its text.
func (in *installer) itemHint(nameW int, hint string) string {
	return strings.Repeat(" ", ui.Indent+2+nameW) + in.th.Grey(ui.Fit(hint, in.room()-2-nameW))
}

func widest(names []string) int {
	return longest(len(names), func(i int) string { return names[i] }) + 2
}

// longest is the widest of n names, in terminal cells, so columns line up for non-ASCII names.
func longest(n int, name func(int) string) int {
	w := 0
	for i := 0; i < n; i++ {
		w = max(w, ansi.StringWidth(name(i)))
	}
	return w
}

// since is the time on the environment's clock since start.
func (in *installer) since(start time.Time) time.Duration { return in.env.Now().Sub(start) }
