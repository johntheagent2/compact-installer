package installer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultRunOnDiskCInstallsTheFiveDefaultApps(t *testing.T) {
	h := newHarness(t)
	code := h.run(flow(pickC, nil, "i")...)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, h.screen())
	}
	want := []string{"Valve.Steam", "Discord.Discord", "Notepad++.Notepad++", "UniKey.UniKey", "7zip.7zip"}
	installs := h.runner.installs()
	if len(installs) != len(want) {
		t.Fatalf("installs = %v", installs)
	}
	for i, id := range want {
		if !strings.Contains(installs[i], "--id "+id+" ") {
			t.Fatalf("install %d = %s, want %s", i, installs[i], id)
		}
		if strings.Contains(installs[i], "--location") {
			t.Fatalf("disk C must use app defaults: %s", installs[i])
		}
	}
	if left := h.leftover(); len(left) != 0 {
		t.Fatalf("unused keys %v", left)
	}
}

func TestVersionFlagPrintsTheVersionAndNothingElse(t *testing.T) {
	h := newHarness(t)
	h.args = []string{"--version"}
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := strings.TrimSpace(h.screen()); got != "1.2.3" {
		t.Fatalf("output = %q", got)
	}
	if len(h.logFiles()) != 0 || len(h.runner.Calls) != 0 {
		t.Fatal("--version must not create a log or run commands")
	}
}

func TestUnknownOptionIsRejectedWithUsage(t *testing.T) {
	h := newHarness(t)
	h.args = []string{"--silent"}
	if code := h.run(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "Usage: compact-installer.exe [--version]")
	if len(h.term.Screens) != 0 {
		t.Fatal("no screen expected")
	}
}

func TestUnsupportedWindowsStopsWithExitCode1(t *testing.T) {
	cases := map[string]func(h *harness){
		"Windows 10": func(h *harness) { h.sys.os.Build = 19045 },
		"ARM64":      func(h *harness) { h.sys.os.NativeArch = "arm64" },
		"Server SKU": func(h *harness) { h.sys.os.ProductType = 3 },
		"32-bit x86": func(h *harness) { h.sys.os.NativeArch = "386" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			mutate(h)
			if code := h.run(); code != 1 {
				t.Fatalf("exit %d", code)
			}
			h.mustContain(h.screen(), "Installer stopped: This installer requires Windows 11 on an Intel/AMD 64-bit PC.")
			h.mustContain(h.log(), "requires Windows 11")
			if len(h.term.Screens) != 0 {
				t.Fatal("no screen expected")
			}
		})
	}
}

func TestRedirectedInputOrOutputIsRefused(t *testing.T) {
	h := newHarness(t)
	h.sys.interactive = false
	if code := h.run(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "redirected input/output is not supported")
	if len(h.term.Screens) != 0 {
		t.Fatal("no screen expected")
	}
}

func TestDoubleClickRunWaitsForAKeyAfterTheSummary(t *testing.T) {
	h := newHarness(t)
	h.sys.ownsConsole = true
	code := h.run(flow(pickC, nil, "i", "x")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "Press any key to exit")
	if left := h.leftover(); len(left) != 0 {
		t.Fatalf("the exit key was not consumed: %v", left)
	}
}

func TestTerminalLaunchExitsWithoutWaiting(t *testing.T) {
	h := newHarness(t)
	h.sys.ownsConsole = false
	h.run(flow(pickC, nil, "i")...)
	h.mustNotContain(h.screen(), "Press any key to exit")
}

func TestMissingOrInvalidAppsJSONIsReportedBeforeAnyScreen(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		h := newHarness(t)
		os.Remove(filepath.Join(h.exeDir, "apps.json"))
		if code := h.run(); code != 1 {
			t.Fatalf("exit %d", code)
		}
		h.mustContain(h.screen(), "Installer stopped: Cannot read apps.json")
		if len(h.term.Screens) != 0 {
			t.Fatal("no screen expected")
		}
	})
	invalid := map[string]struct {
		edit    func(string) string
		message string
	}{
		"duplicate ids": {func(s string) string { return strings.Replace(s, "Discord.Discord", "Valve.Steam", 1) }, "duplicate"},
		"string boolean": {func(s string) string {
			return strings.Replace(s, `"selectedByDefault": true`, `"selectedByDefault": "false"`, 1)
		}, "must be true or false"},
		"invalid folder name": {func(s string) string { return strings.Replace(s, `"Steam"`, `".."`, 1) }, "folder name"},
		"unknown requires":    {func(s string) string { return strings.Replace(s, "OpenJS.NodeJS.LTS\" }", "No.Such.App\" }", 1) }, "requires"},
		"wrong schema":        {func(s string) string { return strings.Replace(s, `"schemaVersion": 1`, `"schemaVersion": 2`, 1) }, "schemaVersion must be 1"},
		"bad architecture":    {func(s string) string { return strings.Replace(s, `"x64"`, `"arm64"`, 1) }, "architecture"},
		"malformed json":      {func(s string) string { return s + "{" }, "Cannot read apps.json"},
	}
	for name, c := range invalid {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			path := filepath.Join(h.exeDir, "apps.json")
			data, _ := os.ReadFile(path)
			edited := c.edit(string(data))
			if edited == string(data) {
				t.Fatal("test edit did not change apps.json")
			}
			mustWrite(t, path, edited)
			if code := h.run(); code != 1 {
				t.Fatalf("exit %d", code)
			}
			h.mustContain(h.screen(), "Installer stopped: ")
			h.mustContain(h.screen(), c.message)
			if len(h.term.Screens) != 0 {
				t.Fatal("no screen expected")
			}
		})
	}
}

func TestRunWithoutAWritableLogFolderSaysSo(t *testing.T) {
	h := newHarness(t)
	mustWrite(t, filepath.Join(h.exeDir, "logs"), "a file where the log folder should be")
	if code := h.run(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "No log could be created. Extract the installer into a folder you can write to.")
	if len(h.term.Screens) != 0 {
		t.Fatal("no screen expected")
	}
}

func TestEachRunWritesItsOwnTimestampedLogBesideTheExe(t *testing.T) {
	h := newHarness(t)
	h.run(keys("esc")...)
	h.run(keys("esc")...)
	files := h.logFiles()
	if len(files) != 2 {
		t.Fatalf("logs = %v", files)
	}
	for _, f := range files {
		if !logName.MatchString(filepath.Base(f)) || !strings.HasPrefix(filepath.Base(f), "install-20261115-210000-123-") {
			t.Fatalf("log name = %s", f)
		}
		data, _ := os.ReadFile(f)
		if !strings.HasPrefix(string(data), "Compact Installer") {
			t.Fatalf("log = %q", data)
		}
	}
}
