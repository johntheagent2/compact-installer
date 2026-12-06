package installer_test

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/muesli/termenv"

	"github.com/johntheagent2/compact-installer/internal/installer"
	"github.com/johntheagent2/compact-installer/internal/runner"
	"github.com/johntheagent2/compact-installer/internal/ui"
)

// teatest registers the -update flag; it also rewrites our golden snapshots.
func updating() bool { f := flag.Lookup("update"); return f != nil && f.Value.String() == "true" }

// ---- scripted terminal driven by teatest ----

type scriptEnded struct{}

type scripted struct {
	inner  tea.Model
	script *keyScript
	ended  bool
	frames []string // the view before the first key and after each key
}

type keyScript struct {
	mu   sync.Mutex
	keys []string
}

func (s *keyScript) pop() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.keys) == 0 {
		return "", false
	}
	k := s.keys[0]
	s.keys = s.keys[1:]
	return k, true
}

func keyMsg(k string) tea.KeyMsg {
	switch k {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEscape}
	case "space":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

func (w *scripted) next() tea.Msg {
	k, ok := w.script.pop()
	if !ok {
		return scriptEnded{}
	}
	return keyMsg(k)
}

func (w *scripted) Init() tea.Cmd { return tea.Batch(w.inner.Init(), w.next) }

func (w *scripted) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(scriptEnded); ok {
		w.ended = true
		return w, tea.Quit
	}
	m, cmd := w.inner.Update(msg)
	w.inner = m
	if _, isKey := msg.(tea.KeyMsg); isKey {
		w.frames = append(w.frames, m.View())
	}
	if _, isKey := msg.(tea.KeyMsg); isKey {
		if f, ok := m.(interface{ Finished() bool }); !ok || !f.Finished() {
			return w, tea.Batch(cmd, w.next)
		}
	}
	return w, cmd
}

func (w *scripted) View() string { return w.inner.View() }

type testTerminal struct {
	t        *testing.T
	out      *bytes.Buffer
	script   *keyScript
	width    int
	height   int
	renderer *lipgloss.Renderer
	h        *harness
	Screens  []string         // the final view of every screen
	Lives    []string         // the view of every screen just before the key that finished it
	Frames   []string         // every intermediate view too
	Steps    []installer.Live // every live step, in order
}

func (tt *testTerminal) Size() (int, int)             { return tt.width, tt.height }
func (tt *testTerminal) Renderer() *lipgloss.Renderer { return tt.renderer }

// RunStep completes the step synchronously; the live area is a real-terminal concern. The
// scripted clock moves on by the time the test says this step takes.
func (tt *testTerminal) RunStep(live installer.Live, work func()) error {
	tt.Steps = append(tt.Steps, live)
	work()
	tt.h.now = tt.h.now.Add(tt.h.steps[live.Label+"|"+live.Detail])
	return nil
}

var errScriptExhausted = errors.New("the key script ran out before the installer finished")

func (tt *testTerminal) RunScreen(m tea.Model) (tea.Model, error) {
	w := &scripted{inner: m, script: tt.script, frames: []string{m.View()}}
	tm := teatest.NewTestModel(tt.t, w, teatest.WithInitialTermSize(tt.width, tt.height))
	tm.WaitFinished(tt.t, teatest.WithFinalTimeout(10*time.Second))
	final := tm.FinalModel(tt.t, teatest.WithFinalTimeout(10*time.Second)).(*scripted)
	if final.ended {
		return nil, errScriptExhausted
	}
	tt.Frames = append(tt.Frames, final.frames...)
	tt.Lives = append(tt.Lives, final.frames[max(len(final.frames)-2, 0)])
	view := final.inner.View()
	tt.Screens = append(tt.Screens, view)
	if view != "" {
		fmt.Fprintln(tt.out, strings.TrimRight(view, "\n"))
	}
	return final.inner, nil
}

// ---- fake command runner ----

type call struct {
	Path string // the program exactly as the installer named it
	Name string // base name without .exe
	Args []string
	Env  []string
}

func (c call) String() string { return strings.TrimSpace(c.Name + " " + strings.Join(c.Args, " ")) }

type rule struct {
	match func(call) bool
	reply func(n int, c call) runner.Result
	hits  int
}

type fakeRunner struct {
	mu    sync.Mutex
	Calls []call
	rules []*rule
}

func hresult(code uint32) int32 { return int32(code) }

func (f *fakeRunner) when(substr string, reply func(n int, c call) runner.Result) {
	f.rules = append(f.rules, &rule{match: func(c call) bool {
		return strings.Contains(c.String(), substr) || strings.Contains(c.Path+" "+strings.Join(c.Args, " "), substr)
	}, reply: reply})
}

func (f *fakeRunner) always(substr string, res runner.Result) {
	f.when(substr, func(int, call) runner.Result { return res })
}

func (f *fakeRunner) Run(name string, args []string, env []string) runner.Result {
	f.mu.Lock()
	defer f.mu.Unlock()
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(name)), ".exe")
	c := call{Path: name, Name: base, Args: args, Env: env}
	f.Calls = append(f.Calls, c)
	// later rules win, so tests can override defaults
	for i := len(f.rules) - 1; i >= 0; i-- {
		r := f.rules[i]
		if r.match(c) {
			r.hits++
			return r.reply(r.hits, c)
		}
	}
	switch {
	case base == "winget" && len(args) > 0 && args[0] == "--version":
		return runner.Result{Output: "v1.29.380"}
	case base == "winget" && len(args) > 0 && args[0] == "list":
		return runner.Result{ExitCode: hresult(0x8A150014), Output: "No installed package matches."}
	case base == "winget" && len(args) > 0 && args[0] == "show":
		return runner.Result{Output: "Verified package installer"}
	case base == "winget":
		return runner.Result{Output: "Installation completed."}
	}
	return runner.Result{Output: "ok"}
}

func (f *fakeRunner) commands() []string {
	var out []string
	for _, c := range f.Calls {
		out = append(out, c.String())
	}
	return out
}

func (f *fakeRunner) matching(substr string) []string {
	var out []string
	for _, c := range f.commands() {
		if strings.Contains(c, substr) {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeRunner) installs() []string { return f.matching("winget install ") }

// ---- fake system ----

type fakeSystem struct {
	disks       []installer.Disk
	os          installer.OSInfo
	ownsConsole bool
	interactive bool
	candidates  []string
}

func (s *fakeSystem) Disks() ([]installer.Disk, error) { return s.disks, nil }
func (s *fakeSystem) OS() (installer.OSInfo, error)    { return s.os, nil }
func (s *fakeSystem) OwnsConsole() bool                { return s.ownsConsole }
func (s *fakeSystem) Interactive() bool                { return s.interactive }
func (s *fakeSystem) WinGetCandidates() []string       { return s.candidates }

// ---- harness ----

type harness struct {
	t        *testing.T
	exeDir   string
	profile  string
	diskD    string // root of the fake D: disk, a real temp folder
	out      *bytes.Buffer
	term     *testTerminal
	runner   *fakeRunner
	sys      *fakeSystem
	now      time.Time
	width    int // window size of the fake terminal
	height   int
	steps    map[string]time.Duration // how long a live step ("label|detail") takes on the scripted clock
	args     []string
	override runner.Runner // replaces the fake runner (seam 2 tests)
}

func moduleRoot() string {
	wd, _ := os.Getwd()
	return filepath.Join(wd, "..", "..")
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	// A short root keeps paths short, so no snapshot line is cut differently on another machine.
	root, err := os.MkdirTemp("", "ci")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	h := &harness{
		t:       t,
		exeDir:  filepath.Join(root, "exe"),
		profile: filepath.Join(root, "profile"),
		diskD:   filepath.Join(root, "disk-d") + `\`,
		out:     &bytes.Buffer{},
		runner:  &fakeRunner{},
		now:     time.Date(2026, 11, 15, 21, 0, 0, 123_000_000, time.UTC),
		width:   wideWidth,
		height:  40,
	}
	for _, d := range []string{h.exeDir, h.profile, h.diskD} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(moduleRoot(), "apps.json"))
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(h.exeDir, "apps.json"), string(data))
	h.writeSetup()
	h.sys = &fakeSystem{
		disks: []installer.Disk{
			{Root: `C:\`, Label: "Windows", FreeBytes: 120 << 30},
			{Root: h.diskD, Label: "Data", FreeBytes: 500 << 30},
		},
		os:          installer.OSInfo{Build: 26100, ProductType: 1, NativeArch: "amd64"},
		interactive: true,
		candidates:  []string{`C:\fake\winget.exe`},
	}
	return h
}

func (h *harness) setupDir() string  { return filepath.Join(h.exeDir, "claude-setup") }
func (h *harness) claudeDir() string { return filepath.Join(h.profile, ".claude") }

func (h *harness) writeSetup() {
	s := h.setupDir()
	mustWrite(h.t, filepath.Join(s, "CLAUDE.md"), "Home is {{USERPROFILE}}\n")
	mustWrite(h.t, filepath.Join(s, "settings.json"), `{ "statusLine": { "command": "node \"{{USERPROFILE_FORWARD}}/.claude/statusline.js\"" }, "x": "{{USERPROFILE_ESCAPED}}\\.claude" }`)
	mustWrite(h.t, filepath.Join(s, "statusline.js"), "console.log(1)")
	mustWrite(h.t, filepath.Join(s, "agents", "worker.md"), "worker")
	mustWrite(h.t, filepath.Join(s, "plugins.json"), `{ "schemaVersion": 1, "marketplaces": [
	 { "name": "m1", "source": "acme/m1", "plugins": ["alpha", "beta"] },
	 { "name": "m2", "source": "https://example.com/m2.git", "plugins": ["gamma"] } ] }`)
	mustWrite(h.t, filepath.Join(s, "skills.json"), `{ "schemaVersion": 1, "sources": [
	 { "source": "acme/one", "skills": [ { "name": "s1", "description": "D1", "selected": true }, { "name": "s2", "description": "D2", "selected": true }, { "name": "s3", "description": "D3", "selected": false } ] },
	 { "source": "acme/two", "skills": [ { "name": "t1", "description": "D4", "selected": false } ] },
	 { "source": "acme/three", "skills": [ { "name": "u1", "description": "D5", "selected": true } ] } ] }`)
}

const (
	wideWidth   = 200
	narrowWidth = 72
)

// narrow makes the fake terminal 72 columns wide.
func (h *harness) narrow() *harness { h.width = narrowWidth; return h }

// fakeRenderer always renders 24-bit colour on a dark background, so snapshots are the same
// everywhere.
func fakeRenderer() *lipgloss.Renderer {
	r := lipgloss.NewRenderer(io.Discard)
	r.SetColorProfile(termenv.TrueColor)
	r.SetHasDarkBackground(true)
	return r
}

// run executes the installer with the scripted keys and returns its exit code.
func (h *harness) run(keys ...string) int {
	h.t.Helper()
	h.term = &testTerminal{t: h.t, out: h.out, script: &keyScript{keys: keys}, width: h.width, height: h.height, renderer: fakeRenderer(), h: h}
	return installer.Run(installer.Env{
		Args:       h.args,
		Version:    "1.2.3",
		Terminal:   h.term,
		Out:        h.out,
		Runner:     h.activeRunner(),
		System:     h.sys,
		ExeDir:     h.exeDir,
		ProfileDir: h.profile,
		Now:        func() time.Time { return h.now },
	})
}

// lastLive is the last screen the user saw before it was answered.
func (h *harness) lastLive() string { return h.term.Lives[len(h.term.Lives)-1] }

// live finds the first screen view containing text.
func (h *harness) live(text string) string {
	h.t.Helper()
	for _, l := range h.term.Lives {
		if strings.Contains(ui.Strip(l), text) {
			return l
		}
	}
	h.t.Fatalf("no screen showed %q:\n%s", text, strings.Join(h.term.Lives, "\n----\n"))
	return ""
}

func (h *harness) leftover() []string { return h.term.script.keys }

func (h *harness) logFiles() []string {
	files, _ := filepath.Glob(filepath.Join(h.exeDir, "logs", "*.log"))
	return files
}

func (h *harness) log() string {
	h.t.Helper()
	files := h.logFiles()
	if len(files) != 1 {
		h.t.Fatalf("want exactly one log, got %v", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		h.t.Fatal(err)
	}
	return string(data)
}

// screen is everything the user saw, without colour codes. raw keeps them.
func (h *harness) screen() string { return ui.Strip(h.out.String()) }
func (h *harness) raw() string    { return h.out.String() }

func (h *harness) mustContain(where, text string) {
	h.t.Helper()
	where = ui.Strip(where)
	if !strings.Contains(where, text) {
		h.t.Fatalf("expected to find %q in:\n%s", text, where)
	}
}

func (h *harness) mustNotContain(where, text string) {
	h.t.Helper()
	where = ui.Strip(where)
	if strings.Contains(where, text) {
		h.t.Fatalf("did not expect %q in:\n%s", text, where)
	}
}

// ---- golden snapshots ----

var logName = regexp.MustCompile(`install-\d{8}-\d{6}-\d{3}-[0-9a-f]{8}\.log`)

func (h *harness) normalize(s string) string {
	s = strings.ReplaceAll(s, h.exeDir, "<EXE>")
	s = strings.ReplaceAll(s, h.profile, "<PROFILE>")
	s = strings.ReplaceAll(s, strings.TrimSuffix(h.diskD, `\`), "<DISK-D>")
	s = logName.ReplaceAllString(s, "install-<STAMP>.log")
	return strings.ReplaceAll(s, "\r\n", "\n")
}

func (h *harness) golden(name, got string) {
	h.t.Helper()
	got = h.normalize(got)
	path := filepath.Join("testdata", "golden", name+".txt")
	if updating() {
		mustWrite(h.t, path, got)
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		h.t.Fatalf("missing snapshot %s (run with -update): %v", path, err)
	}
	if strings.ReplaceAll(string(want), "\r\n", "\n") != got {
		h.t.Fatalf("snapshot %s differs.\n--- want\n%s\n--- got\n%s", name, want, got)
	}
}

// section returns the text of the screen transcript from the first occurrence of from up to
// (not including) the first following occurrence of to.
func section(s, from, to string) string {
	i := strings.Index(s, from)
	if i < 0 {
		return ""
	}
	rest := s[i:]
	if j := strings.Index(rest[len(from):], to); j >= 0 {
		rest = rest[:len(from)+j]
	}
	return rest
}

// ---- common key sequences ----

// To disk C then through the default selection to the dry-run result prompt.
var (
	pickC       = []string{"enter"}
	pickD       = []string{"down", "enter"}
	toReview    = []string{"enter"}
	startDryRun = []string{"enter"}
)

func join(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func keys(k ...string) []string { return k }

// pick returns the keys that deselect everything and then tick the apps at the given catalog
// positions (Steam 0, Discord 1, Notepad++ 2, UniKey 3, 7-Zip 4, Everything 5, VLC 6,
// PowerToys 7, Claude Code 8, Node.js 9).
func pick(indices ...int) []string {
	out := []string{"d"}
	pos := 0
	for _, i := range indices {
		for ; pos < i; pos++ {
			out = append(out, "down")
		}
		out = append(out, "space")
	}
	return out
}

const (
	appSteam, appDiscord, appNotepad, appUniKey, app7Zip = 0, 1, 2, 3, 4
	appClaude, appNode                                   = 8, 9
)

// flow is: disk keys, app screen keys, Enter (review), Enter (dry run), then the rest.
func flow(disk []string, apps []string, rest ...string) []string {
	return join(disk, apps, keys("enter", "enter"), rest)
}

// claudeFlow also passes the skill screen with Enter.
func claudeFlow(disk []string, apps []string, rest ...string) []string {
	return join(disk, apps, keys("enter", "enter", "enter"), rest)
}

func (f *fakeRunner) callsTo(path string) []call {
	var out []call
	for _, c := range f.Calls {
		if c.Path == path {
			out = append(out, c)
		}
	}
	return out
}

func (h *harness) mustMatch(where, pattern string) {
	h.t.Helper()
	where = ui.Strip(where)
	if !regexp.MustCompile(pattern).MatchString(where) {
		h.t.Fatalf("expected to match %q in: %s", pattern, where)
	}
}

func (h *harness) activeRunner() runner.Runner {
	if h.override != nil {
		return h.override
	}
	return h.runner
}
