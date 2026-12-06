// Package installer is the installer entry point and everything behind it.
package installer

import (
	"io"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/johntheagent2/compact-installer/internal/runner"
)

// Disk is a local fixed disk.
type Disk struct {
	Root      string // e.g. `D:\`
	Label     string
	FreeBytes uint64
}

// OSInfo describes the operating system.
type OSInfo struct {
	Build       int
	ProductType int    // 1 = workstation
	NativeArch  string // "amd64", "arm64", ...
}

// System supplies facts about the machine.
type System interface {
	Disks() ([]Disk, error)
	OS() (OSInfo, error)
	// OwnsConsole is true when this process is the only one attached to its console (double-click).
	OwnsConsole() bool
	// Interactive is false when input or output is redirected.
	Interactive() bool
	// WinGetCandidates lists existing winget.exe files: on PATH, the WindowsApps alias, the
	// App Installer package.
	WinGetCandidates() []string
}

// Terminal runs one screen (a Bubble Tea model) to completion and returns the final model.
type Terminal interface {
	RunScreen(m tea.Model) (tea.Model, error)
	// RunStep runs work while showing a live area (spinner, label and, for installation, a bar
	// counting finished apps). The area is gone when work returns, so nothing but what the
	// caller prints stays in the history.
	RunStep(live Live, work func()) error
	// Size is the window width and height in cells.
	Size() (width, height int)
	// Renderer carries the colour profile and the light or dark background.
	Renderer() *lipgloss.Renderer
}

// Env is everything the installer touches outside itself.
type Env struct {
	Args       []string
	Version    string
	Terminal   Terminal
	Out        io.Writer
	Runner     runner.Runner
	System     System
	ExeDir     string
	ProfileDir string
	Now        func() time.Time
}
