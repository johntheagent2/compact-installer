// Command compact-installer is the Compact Installer for Windows 11 x64.
package main

import (
	"os"
	"path/filepath"
	"time"

	"github.com/johntheagent2/compact-installer/internal/installer"
	"github.com/johntheagent2/compact-installer/internal/runner"
)

// version is stamped in at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	exe, err := os.Executable()
	if err != nil {
		os.Stderr.WriteString("Cannot locate the installer: " + err.Error() + "\n")
		os.Exit(1)
	}
	profile := os.Getenv("USERPROFILE")
	if profile == "" {
		profile, _ = os.UserHomeDir()
	}
	sys := newSystem()
	os.Exit(installer.Run(installer.Env{
		Args:       os.Args[1:],
		Version:    version,
		Terminal:   installer.TeaTerminal{In: os.Stdin, Out: os.Stdout},
		Out:        os.Stdout,
		Runner:     runner.Exec{PathSources: machineAndUserPath},
		System:     sys,
		ExeDir:     filepath.Dir(exe),
		ProfileDir: profile,
		Now:        time.Now,
	}))
}
