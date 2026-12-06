// Package fakebin builds the fake winget, claude and npx programs used by tests.
package fakebin

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// Dir holds the built fake programs.
type Dir struct{ Path string }

// Build compiles the fakes from testdata/fakes into a fresh temp folder.
func Build(t testing.TB) Dir {
	t.Helper()
	dir := t.TempDir()
	root := moduleRoot()
	goTool := filepath.Join(runtime.GOROOT(), "bin", "go.exe")
	build := func(src, out string) {
		cmd := exec.Command(goTool, "build", "-o", filepath.Join(dir, out), "./"+src)
		cmd.Dir = root
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("building %s: %v\n%s", src, err, b)
		}
	}
	build("testdata/fakes/winget", "winget.exe")
	build("testdata/fakes/claudetool", "claude.exe")
	build("testdata/fakes/claudetool", "npx.exe")
	return Dir{Path: dir}
}

func (d Dir) Winget() string { return filepath.Join(d.Path, "winget.exe") }
func (d Dir) Claude() string { return filepath.Join(d.Path, "claude.exe") }
func (d Dir) Npx() string    { return filepath.Join(d.Path, "npx.exe") }

func moduleRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}
