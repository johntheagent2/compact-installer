// Package runner runs external programs and normalizes what they return.
package runner

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ErrNotFound means the program could not be located.
var ErrNotFound = errors.New("executable not found")

// Result is the outcome of one command. Err is set only when the program could not be run at all.
type Result struct {
	ExitCode int32 // the raw 32-bit exit code; HRESULTs are negative
	Output   string
	Err      error
}

// Runner runs a named program with arguments and extra KEY=VALUE environment entries.
type Runner interface {
	Run(name string, args []string, extraEnv []string) Result
}

// Exec is the real runner.
type Exec struct {
	// PathSources, when set, returns the machine and user PATH values. The program is then
	// looked up (and started) with PATH rebuilt from machine, user and process values.
	PathSources func() (machine, user string)
}

var ansi = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

func (e Exec) Run(name string, args []string, extraEnv []string) Result {
	env := os.Environ()
	path := os.Getenv("PATH")
	if e.PathSources != nil {
		machine, user := e.PathSources()
		var parts []string
		for _, p := range []string{machine, user, path} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		path = strings.Join(parts, ";")
		env = append(env, "PATH="+path)
	}
	exe, err := lookup(name, path)
	if err != nil {
		return Result{ExitCode: -1, Output: err.Error(), Err: err}
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(env, extraEnv...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	runErr := cmd.Run()
	out := clean(buf.Bytes())
	var exitErr *exec.ExitError
	switch {
	case runErr == nil:
		return Result{Output: out}
	case errors.As(runErr, &exitErr):
		return Result{ExitCode: int32(uint32(exitErr.ExitCode())), Output: out}
	default:
		return Result{ExitCode: -1, Output: runErr.Error(), Err: runErr}
	}
}

func clean(b []byte) string {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	s := string(b)
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	s = ansi.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimRight(s, " \t\n")
}

func lookup(name, path string) (string, error) {
	exts := []string{".exe", ".cmd", ".bat", ".com"}
	hasExt := filepath.Ext(name) != ""
	try := func(base string) (string, bool) {
		cands := []string{}
		if hasExt {
			cands = append(cands, base)
		}
		for _, x := range exts {
			cands = append(cands, base+x)
		}
		for _, c := range cands {
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return c, true
			}
		}
		return "", false
	}
	if strings.ContainsAny(name, `\/`) {
		if p, ok := try(name); ok {
			return p, nil
		}
		return "", fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		if p, ok := try(filepath.Join(dir, name)); ok {
			return p, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrNotFound, name)
}
