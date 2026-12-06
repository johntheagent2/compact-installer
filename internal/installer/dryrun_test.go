package installer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johntheagent2/compact-installer/internal/runner"
)

const notInstalled = 0x8A150014

func TestDryRunResultScreen(t *testing.T) {
	h := newHarness(t)
	h.runner.always("list --id Discord.Discord", runner.Result{Output: "Already installed"})
	code := h.run(flow(pickD, nil, "x")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.golden("dry-run-result", section(h.screen(), "DRY RUN", "Cancelled."))
}

func TestDryRunChecksPinnedPackageWithoutRunningAnInstaller(t *testing.T) {
	h := newHarness(t)
	h.run(flow(pickC, pick(appUniKey), "x")...)
	h.mustContain(strings.Join(h.runner.matching("show --id UniKey.UniKey"), "|"), "--version 4.6.230919 --architecture x64")
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("the dry run ran an installer: %v", got)
	}
	log := h.log()
	h.mustContain(log, `winget install --id "UniKey.UniKey" --exact --source winget --silent --no-upgrade --accept-package-agreements --accept-source-agreements --disable-interactivity --version "4.6.230919" --architecture x64`)
	h.mustContain(log, "UniKey: PASS - App default location")
	h.mustContain(h.screen(), "Dry run passed. I: Install | C: Change selection | Any other key: Exit")
}

func TestDryRunNeverCreatesFoldersOrProbeFiles(t *testing.T) {
	h := newHarness(t)
	h.run(flow(pickD, nil, "x")...)
	if _, err := os.Stat(filepath.Join(h.diskD, "Apps")); err == nil {
		t.Fatal("the dry run created the Apps folder")
	}
}

func TestMissingPackageFailsTheDryRunAndBlocksInstallation(t *testing.T) {
	h := newHarness(t)
	h.runner.always("show --id Valve.Steam", runner.Result{ExitCode: hresult(notInstalled), Output: "Package unavailable"})
	code := h.run(flow(pickC, pick(appSteam), "x", "esc")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "Steam: FAILED - Package verification failed: 0x8A150014. Package unavailable")
	h.mustContain(h.screen(), "Verification failed. Installation blocked. Press a key to change selection.")
	h.mustNotContain(h.screen(), "Dry run passed")
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs = %v", got)
	}
	// The key press returns to the disk screen.
	if last := h.term.Screens[len(h.term.Screens)-1]; !strings.Contains(last, "STEP 1 / 3") {
		t.Fatalf("last screen:\n%s", last)
	}
}

func TestInstalledAppCheckErrorFailsTheDryRun(t *testing.T) {
	h := newHarness(t)
	h.runner.always("list --id Valve.Steam", runner.Result{ExitCode: hresult(0x8A150045), Output: "Cannot open package source."})
	h.run(flow(pickC, pick(appSteam), "x", "esc")...)
	h.mustContain(h.screen(), "Steam: FAILED - Installed-app check failed: Cannot open package source.")
}

func TestAlreadyInstalledAppsPassAndAreSkipped(t *testing.T) {
	h := newHarness(t)
	h.runner.always("list --id Valve.Steam", runner.Result{Output: "Already installed"})
	code := h.run(flow(pickC, pick(appSteam, appDiscord), "i")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "Steam: PASS - already installed; will skip.")
	for _, c := range h.runner.installs() {
		h.mustNotContain(c, "Valve.Steam")
	}
	h.mustMatch(h.screen(), `Steam\s+Skipped\s+Already installed\.`)
}

func TestDryRunFailsWhenTheSelectedDiskDisappears(t *testing.T) {
	h := newHarness(t)
	h.runner.when("--version", func(int, call) runner.Result {
		h.sys.disks = h.sys.disks[:1]
		return runner.Result{Output: "v1.29.380"}
	})
	h.run(flow(pickD, pick(appSteam), "x", "x")...)
	h.mustContain(h.screen(), "FAILED: Selected disk is unavailable.")
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs = %v", got)
	}
}

func TestDryRunFailsWhenACustomDestinationFolderAlreadyExists(t *testing.T) {
	h := newHarness(t)
	if err := os.MkdirAll(filepath.Join(h.diskD, "Apps", "Steam"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.run(flow(pickD, pick(appSteam), "x", "esc")...)
	h.mustContain(h.screen(), "Steam: FAILED - Destination already exists: "+h.diskD+`Apps\Steam`)
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs = %v", got)
	}
}

func TestDryRunFailsWhenAParentOfTheDestinationIsAFile(t *testing.T) {
	h := newHarness(t)
	mustWrite(t, filepath.Join(h.diskD, "Apps"), "not a folder")
	h.run(flow(pickD, pick(appSteam), "x", "esc")...)
	h.mustContain(h.screen(), "Steam: FAILED - Destination parent is not a folder: "+h.diskD+"Apps")
}

func TestChangingTheSelectionAlwaysRunsTheDryRunAgain(t *testing.T) {
	h := newHarness(t)
	h.run(join(flow(pickC, pick(appSteam), "c"), pickC, pick(appSteam), keys("enter", "enter", "x"))...)
	if n := len(h.runner.matching("show --id Valve.Steam")); n != 2 {
		t.Fatalf("show ran %d times", n)
	}
}

func TestDryRunListsTheClaudeSetupPlan(t *testing.T) {
	h := newHarness(t)
	mustWrite(t, filepath.Join(h.claudeDir(), "CLAUDE.md"), "old")
	h.run(claudeFlow(pickC, pick(appClaude), "x")...)
	log := h.log()
	for _, want := range []string{
		"Claude setup: PASS - files will be written to " + h.claudeDir(),
		`  Write: CLAUDE.md`, `  Write: settings.json`, `  Write: statusline.js`, `  Write: agents\worker.md`,
		"  Back up: CLAUDE.md", "  Plugin: alpha (acme/m1)", "  Plugin: gamma (https://example.com/m2.git)",
		"  Skills from acme/one: s1, s2", "  Skills from acme/three: u1",
		"Node.js: PASS - App default location (added for Claude Code)",
	} {
		h.mustContain(log, want)
	}
	h.mustNotContain(log, "Back up: settings.json")
	h.mustNotContain(log, "s3")
	if got := h.runner.matching("npx"); len(got) != 0 {
		t.Fatalf("npx ran during the dry run: %v", got)
	}
	if got := h.runner.matching("claude"); len(got) != 0 {
		t.Fatalf("claude ran during the dry run: %v", got)
	}
	if _, err := os.Stat(filepath.Join(h.claudeDir(), "settings.json")); err == nil {
		t.Fatal("the dry run wrote setup files")
	}
}

func TestDryRunFailsOnABrokenClaudeSetup(t *testing.T) {
	cases := map[string]func(h *harness){
		"missing folder": func(h *harness) {
			h.runner.when("--version", func(int, call) runner.Result {
				os.RemoveAll(h.setupDir())
				return runner.Result{Output: "v1.29.380"}
			})
		},
		"missing plugins": func(h *harness) { os.Remove(filepath.Join(h.setupDir(), "plugins.json")) },
		"invalid plugins": func(h *harness) {
			mustWrite(h.t, filepath.Join(h.setupDir(), "plugins.json"), `{ "schemaVersion": 5 }`)
		},
		"invalid settings": func(h *harness) { mustWrite(h.t, filepath.Join(h.setupDir(), "settings.json"), `{ "model": `) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			mutate(h)
			code := h.run(claudeFlow(pickC, pick(appClaude), "x", "esc")...)
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, h.screen())
			}
			h.mustContain(h.screen(), "Claude setup: FAILED - ")
			h.mustContain(h.screen(), "Installation blocked")
			if got := h.runner.installs(); len(got) != 0 {
				t.Fatalf("installs = %v", got)
			}
		})
	}
}

func TestDryRunIgnoresTheClaudeSetupWhenClaudeCodeIsNotSelected(t *testing.T) {
	h := newHarness(t)
	os.RemoveAll(h.setupDir())
	h.run(flow(pickC, pick(appSteam), "x")...)
	h.mustNotContain(h.screen(), "Claude setup")
	h.mustContain(h.screen(), "Dry run passed")
}

func TestNodeIsAddedForClaudeCodeWhenWinGetDoesNotFindIt(t *testing.T) {
	h := newHarness(t)
	h.run(claudeFlow(pickC, pick(appSteam, appClaude), "i")...)
	var ids []string
	for _, c := range h.runner.installs() {
		fields := strings.Fields(c)
		ids = append(ids, fields[3])
	}
	if got := strings.Join(ids, ","); got != "Valve.Steam,OpenJS.NodeJS.LTS,Anthropic.ClaudeCode" {
		t.Fatalf("install order = %s", got)
	}
	h.mustContain(h.screen(), "Node.js added for Claude Code.")
	h.mustContain(h.screen(), "Node.js: App default location - added for Claude Code unless already installed")
}

func TestNodeIsNotAddedWhenWinGetFindsItInstalled(t *testing.T) {
	h := newHarness(t)
	h.runner.always("list --id OpenJS.NodeJS.LTS", runner.Result{Output: "Already installed"})
	h.run(claudeFlow(pickC, pick(appClaude), "i")...)
	if got := h.runner.installs(); len(got) != 1 || !strings.Contains(got[0], "Anthropic.ClaudeCode") {
		t.Fatalf("installs = %v", got)
	}
	h.mustNotContain(h.screen(), "added for Claude Code.")
}

func TestNodeIsNotAddedTwiceWhenTheUserSelectedIt(t *testing.T) {
	h := newHarness(t)
	h.run(claudeFlow(pickC, pick(appClaude, appNode), "i")...)
	var ids []string
	for _, c := range h.runner.installs() {
		ids = append(ids, strings.Fields(c)[3])
	}
	if got := strings.Join(ids, ","); got != "Anthropic.ClaudeCode,OpenJS.NodeJS.LTS" {
		t.Fatalf("install order = %s", got)
	}
	h.mustNotContain(h.screen(), "added for Claude Code.")
}

func TestFailedInstalledCheckWhileAddingRequiredAppsReturnsWithTheError(t *testing.T) {
	h := newHarness(t)
	h.runner.always("list --id OpenJS.NodeJS.LTS", runner.Result{ExitCode: hresult(0x8A150045), Output: "Cannot open package source."})
	h.run(claudeFlow(pickC, pick(appClaude), "esc")...)
	frames := strings.Join(h.term.Frames, "|")
	h.mustContain(frames, "Could not check installed apps (0x8A150045). Cannot open package source.")
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs = %v", got)
	}
}
