package installer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/johntheagent2/compact-installer/internal/runner"
	"github.com/johntheagent2/compact-installer/internal/ui"
)

func TestAppSelectionOnANarrowWindowDropsDescriptionsAndKeepsNames(t *testing.T) {
	h := newHarness(t).narrow()
	h.run(join(pickC, keys("down", "down", "esc", "esc"))...)
	h.golden("app-selection-narrow", h.term.Lives[1])
	live := ui.Strip(h.term.Lives[1])
	for _, want := range []string{"Steam", "Notepad++", "Node.js", "▸ ◼ Notepad++", "◻ Everything"} {
		h.mustContain(live, want)
	}
	for _, gone := range []string{"Gaming", "Text editor", "JavaScript runtime"} {
		h.mustNotContain(live, gone)
	}
	for _, line := range strings.Split(live, "\n") {
		if ansi.StringWidth(line) > narrowWidth {
			t.Fatalf("line wider than the window: %q", line)
		}
	}
}

func TestFailedDryRunShowsReasonsAndHintsAndBlocksInstallation(t *testing.T) {
	h := newHarness(t)
	h.runner.always("show --id UniKey.UniKey", runner.Result{ExitCode: hresult(notInstalled), Output: "No package found."})
	if err := os.MkdirAll(filepath.Join(h.diskD, "Apps", "7-Zip"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.runner.always("list --id Discord.Discord", runner.Result{Output: "Already installed"})
	code := h.run(flow(pickD, nil, "x", "esc")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.golden("dry-run-failed", h.raw())
	h.mustMatch(h.screen(), `✘ UniKey\s+package version not found\n\s+4\.6\.230919 x64 · check apps\.json`)
	h.mustMatch(h.screen(), `✘ dry run\s+2 problems · installation blocked`)
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs = %v", got)
	}
}

func TestDryRunLogKeepsTheCommandsAndCheckingLinesButTheScreenDoesNot(t *testing.T) {
	h := newHarness(t)
	h.run(flow(pickC, pick(appSteam, appDiscord), "x")...)
	log := h.log()
	h.mustContain(log, "Checking Steam...")
	h.mustContain(log, "Checking Discord...")
	h.mustContain(log, `winget install --id "Valve.Steam" --exact --source winget --silent --no-upgrade`)
	h.mustContain(log, `winget install --id "Discord.Discord" --exact`)
	screen := h.screen()
	for _, noise := range []string{"Checking", "winget install", "--accept-package-agreements", "--exact", "Dry run log:"} {
		h.mustNotContain(screen, noise)
	}
	// The log path is shown once, at the end of the dry run.
	if n := strings.Count(screen, h.logFiles()[0]); n != 2 { // dry run, cancelled
		t.Fatalf("log path shown %d times:\n%s", n, screen)
	}
}

func scriptedInstall(h *harness) {
	h.steps = map[string]time.Duration{
		"Steam|installing":   62 * time.Second,
		"7-Zip|installing":   0, // set per attempt below
		"Discord|installing": 8 * time.Second,
	}
}

func TestInstallWithAFailureARetryAndTheSummary(t *testing.T) {
	h := newHarness(t)
	scriptedInstall(h)
	h.runner.always("list --id Discord.Discord", runner.Result{Output: "Already installed"})
	h.runner.when("install --id 7zip.7zip", func(n int, c call) runner.Result {
		if n == 1 {
			h.now = h.now.Add(5 * time.Second)
			return failDownload()
		}
		h.now = h.now.Add(3 * time.Second)
		return okResult()
	})
	code := h.run(flow(pickC, pick(appSteam, appDiscord, app7Zip), "i", "y")...)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, h.screen())
	}
	h.golden("install-retry", h.raw())
	h.mustMatch(h.screen(), `✔ Steam\s+installed · 1m 02s`)
	h.mustMatch(h.screen(), `✘ 7-Zip\s+failed · 0x8A150008`)
	h.mustMatch(h.screen(), `✔ 7-Zip\s+installed · 3s`)
	h.mustMatch(h.screen(), `✔ done\s+2 installed · 1 skipped · 1m 18s`)
	h.mustNotContain(h.screen(), "Checking")
	// the install steps carry the bar's numbers
	var bars []string
	for _, l := range h.term.Steps {
		if l.Total > 0 {
			bars = append(bars, l.Label+":"+string(rune('0'+l.Done))+"/"+string(rune('0'+l.Total)))
		}
	}
	if got := strings.Join(bars, " "); got != "Steam:0/3 Discord:1/3 7-Zip:2/3 7-Zip:0/1" {
		t.Fatalf("bar steps = %s", got)
	}
}

func TestClaudeSetupWithASetupWarning(t *testing.T) {
	h := newHarness(t)
	mustWrite(t, filepath.Join(h.claudeDir(), "CLAUDE.md"), "old")
	h.steps = map[string]time.Duration{"Node.js|installing": 12 * time.Second, "Claude Code|installing": 20 * time.Second, "Applying Claude setup|": 5 * time.Second}
	h.runner.always("claude plugin install alpha", runner.Result{ExitCode: 1, Output: "Simulated failure: network unreachable."})
	code := claudeRun(h, "i")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.golden("claude-setup-warning", h.raw())
	h.mustMatch(h.screen(), `! Plugin  alpha · could not be installed · exit 1`)
	h.mustMatch(h.screen(), `✔ done\s+2 installed · 1 setup warning · 37s`)
	h.mustContain(h.screen(), "Backed up 1 file")
	h.mustContain(h.screen(), `.claude\backups\compact-installer-`)
	h.mustContain(h.screen(), "Next: run claude and sign in.")
}

func TestPlainTextStillShowsEveryStatusThroughItsSymbol(t *testing.T) {
	h := newHarness(t)
	scriptedInstall(h)
	h.runner.always("list --id Discord.Discord", runner.Result{Output: "Already installed"})
	h.runner.when("install --id 7zip.7zip", func(n int, c call) runner.Result { return failDownload() })
	h.run(flow(pickC, pick(appSteam, appDiscord, app7Zip), "i", "n")...)
	plain := h.screen()
	if strings.Contains(plain, "\x1b") {
		t.Fatal("colour codes were not removed")
	}
	h.golden("plain-install-failure", plain)
	for _, want := range []string{
		"✔ disk", "✔ apps", "✔ review", "✔ dry run", // finished and successful tags
		"▸ install", "▸ retry", // in progress
		"✘ failed",                        // failed
		"✔ Steam", "↷ Discord", "✘ 7-Zip", // per app
		"✔ done",
	} {
		h.mustContain(plain, want)
	}

	w := newHarness(t)
	w.sys.candidates = nil
	w.run(flow(pickC, pick(appSteam), "x", "esc")...)
	w.mustContain(w.screen(), "! winget")

	f := newHarness(t)
	f.runner.always("show --id Valve.Steam", runner.Result{ExitCode: hresult(notInstalled)})
	f.run(flow(pickC, pick(appSteam), "x", "esc")...)
	f.mustContain(f.screen(), "✘ dry run")
	f.mustContain(f.screen(), "✘ Steam")
}

func TestListsTallerThanTheWindowScrollAndKeepTheHighlightedRowVisible(t *testing.T) {
	h := newHarness(t)
	h.height = 12
	h.run(join(pickC, keys("down", "down", "down", "down", "down", "down", "down", "down", "down", "esc", "esc"))...)
	checked := 0
	for _, f := range h.term.Frames {
		f = ui.Strip(f)
		if !strings.Contains(f, "Choose what to install") {
			continue
		}
		checked++
		if n := len(strings.Split(f, "\n")); n >= 12 {
			t.Fatalf("view is %d lines in a 12 line window:\n%s", n, f)
		}
		if !strings.Contains(f, "▸ ◼") && !strings.Contains(f, "▸ ◻") {
			t.Fatalf("the highlighted row is not visible:\n%s", f)
		}
	}
	if checked < 10 {
		t.Fatalf("only %d frames checked", checked)
	}
	last := ""
	for _, f := range h.term.Frames {
		if strings.Contains(ui.Strip(f), "▸ ◻ Node.js") {
			last = ui.Strip(f)
		}
	}
	if last == "" {
		t.Fatal("the last app never became visible")
	}
}
