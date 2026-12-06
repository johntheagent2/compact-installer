package runner_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johntheagent2/compact-installer/internal/fakebin"
	"github.com/johntheagent2/compact-installer/internal/runner"
)

func TestRealRunnerAgainstFakeProgram(t *testing.T) {
	fakes := fakebin.Build(t)
	r := runner.Exec{}
	calls := filepath.Join(t.TempDir(), "calls.txt")
	t.Setenv("COMPACT_TEST_CALLS", calls)

	t.Run("converts a negative HRESULT to a 32-bit exit code", func(t *testing.T) {
		t.Setenv("COMPACT_TEST_SCENARIO", "ansi-utf8")
		res := r.Run(fakes.Winget(), []string{"install"}, nil)
		if res.Err != nil {
			t.Fatal(res.Err)
		}
		if uint32(res.ExitCode) != 0x8A150008 || res.ExitCode >= 0 {
			t.Fatalf("exit code = %#x (%d)", uint32(res.ExitCode), res.ExitCode)
		}
	})

	t.Run("combines stdout and stderr, strips ANSI and decodes UTF-8", func(t *testing.T) {
		t.Setenv("COMPACT_TEST_SCENARIO", "ansi-utf8")
		res := r.Run(fakes.Winget(), []string{"install"}, nil)
		want := "Green \u00e9\u00e8 Vi\u1ec7t\nred err"
		if res.Output != want {
			t.Fatalf("output = %q, want %q", res.Output, want)
		}
	})

	t.Run("passes extra environment variables only to the child", func(t *testing.T) {
		t.Setenv("COMPACT_TEST_SCENARIO", "env")
		os.Unsetenv("DO_NOT_TRACK")
		res := r.Run(fakes.Winget(), []string{"x"}, []string{"DO_NOT_TRACK=1", "EXTRA=yes"})
		if res.Output != "DO_NOT_TRACK=1 EXTRA=yes" {
			t.Fatalf("output = %q", res.Output)
		}
		if os.Getenv("DO_NOT_TRACK") != "" {
			t.Fatal("variable leaked into the installer process")
		}
	})

	t.Run("reports a missing program as not found", func(t *testing.T) {
		res := r.Run("definitely-not-installed-tool", nil, nil)
		if !errors.Is(res.Err, runner.ErrNotFound) {
			t.Fatalf("err = %v", res.Err)
		}
	})

	t.Run("finds tools on a refreshed PATH from the machine and user environment", func(t *testing.T) {
		t.Setenv("COMPACT_TEST_SCENARIO", "success")
		t.Setenv("PATH", `C:\Windows\System32`)
		refreshed := runner.Exec{PathSources: func() (string, string) { return `C:\nowhere`, fakes.Path }}
		res := refreshed.Run("claude", []string{"plugin", "install", "alpha"}, nil)
		if res.Err != nil || res.ExitCode != 0 || res.Output != "ok" {
			t.Fatalf("res = %+v", res)
		}
		if res := r.Run("claude", nil, nil); !errors.Is(res.Err, runner.ErrNotFound) {
			t.Fatalf("without refresh the tool must not be found: %+v", res)
		}
	})

	t.Run("fails with the fake's own exit code", func(t *testing.T) {
		t.Setenv("COMPACT_TEST_FAIL", "boom")
		res := r.Run(fakes.Claude(), []string{"boom"}, nil)
		if res.ExitCode != 1 || !strings.Contains(res.Output, "network unreachable") {
			t.Fatalf("res = %+v", res)
		}
	})
}
