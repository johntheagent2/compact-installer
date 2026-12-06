package installer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johntheagent2/compact-installer/internal/runner"
)

const (
	downloadFailed = 0x8A150008
)

func failDownload() runner.Result {
	return runner.Result{ExitCode: hresult(downloadFailed), Output: "Download failed: connection lost."}
}

func TestInstallsOnlyTheChosenAppWithItsExactIdentityWithoutUpgrading(t *testing.T) {
	h := newHarness(t)
	code := h.run(flow(pickC, pick(appNotepad), "i")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var install call
	var n int
	for _, c := range h.runner.Calls {
		if c.Name == "winget" && c.Args[0] == "install" {
			install, n = c, n+1
		}
	}
	if n != 1 {
		t.Fatalf("installs = %v", h.runner.installs())
	}
	want := "install --id Notepad++.Notepad++ --exact --source winget --silent --no-upgrade --accept-package-agreements --accept-source-agreements --disable-interactivity"
	if got := strings.Join(install.Args, " "); got != want {
		t.Fatalf("install args =\n%s\nwant\n%s", got, want)
	}
	for _, bad := range []string{"--allow-reboot", "--force", "--ignore-security-hash"} {
		h.mustNotContain(install.String(), bad)
	}
	h.mustContain(h.screen(), "[1/1] Notepad++")
	h.mustMatch(h.screen(), `Notepad\+\+\s+Installed\s+Installation completed\.`)
}

func TestPinnedVersionArchitectureAndLocationArePassedToWinGet(t *testing.T) {
	h := newHarness(t)
	h.run(flow(pickD, pick(appUniKey), "i")...)
	got := h.runner.installs()
	if len(got) != 1 {
		t.Fatalf("installs = %v", got)
	}
	h.mustContain(got[0], "--version 4.6.230919 --architecture x64 --location "+h.diskD+`Apps\UniKey`)
}

func TestSkipsExistingAppContinuesAfterFailureAndReportsDetailsAtTheEnd(t *testing.T) {
	h := newHarness(t)
	h.runner.always("list --id Valve.Steam", runner.Result{Output: "Application deja installee"})
	h.runner.always("install --id Discord.Discord", failDownload())
	code := h.run(flow(pickC, pick(appSteam, appDiscord, appNotepad), "i", "n")...)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	for _, c := range h.runner.installs() {
		h.mustNotContain(c, "Valve.Steam")
	}
	if len(h.runner.installs()) != 2 {
		t.Fatalf("installs = %v", h.runner.installs())
	}
	summary := section(h.screen(), "Installation summary", "Retry 1 failed")
	h.golden("summary-with-failure", summary)
	for _, want := range []string{"Failed apps:", "Discord (Discord.Discord): Installation failed (0x8A150008). Download failed: connection lost.", "Log: " + h.logFiles()[0]} {
		h.mustContain(summary, want)
	}
	h.mustContain(h.screen(), "[2/3] Discord")
}

func TestRetryRunsOnlyTheFailedAppsAndKeepsEarlierErrorsInTheLog(t *testing.T) {
	h := newHarness(t)
	h.runner.when("install --id Discord.Discord", func(n int, c call) runner.Result {
		if n == 1 {
			return failDownload()
		}
		return okResult()
	})
	code := h.run(flow(pickC, pick(appSteam, appDiscord, appNotepad), "i", "y")...)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, h.screen())
	}
	count := func(id string) int { return len(h.runner.matching("install --id " + id + " ")) }
	if count("Discord.Discord") != 2 || count("Valve.Steam") != 1 || count("Notepad++.Notepad++") != 1 {
		t.Fatalf("installs = %v", h.runner.installs())
	}
	log := h.log()
	h.mustContain(log, "Download failed: connection lost.")
	h.mustContain(log, "Retrying failed apps...")
	last := log[strings.LastIndex(log, "Installation summary"):]
	h.mustNotContain(last, "Failed apps:")
	h.mustContain(h.screen(), "[1/1] Discord")
}

func TestFailedInstalledCheckDuringInstallationIsAFailureNotAReasonToInstall(t *testing.T) {
	h := newHarness(t)
	h.runner.when("list --id Valve.Steam", func(n int, c call) runner.Result {
		if n == 1 { // the dry run
			return runner.Result{ExitCode: hresult(notInstalled)}
		}
		return runner.Result{ExitCode: hresult(0x8A150045), Output: "Cannot open package source."}
	})
	code := h.run(flow(pickC, pick(appSteam), "i", "n")...)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.log(), "Could not check installed apps (0x8A150045). Cannot open package source.")
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs = %v", got)
	}
}

func TestRestartRequiredIsInstalledWithANoteAndNeverRestartsWindows(t *testing.T) {
	h := newHarness(t)
	h.runner.always("install --id Valve.Steam", runner.Result{ExitCode: hresult(0x8A150109)})
	code := h.run(flow(pickC, pick(appSteam), "i")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.mustMatch(h.screen(), `Steam\s+Installed\s+Restart Windows to finish installation\.`)
	for _, c := range h.runner.commands() {
		if strings.Contains(c, "shutdown") || strings.Contains(c, "restart") {
			t.Fatalf("restart requested: %s", c)
		}
	}
}

func TestAlreadyInstalledExitCodesAreSkipped(t *testing.T) {
	h := newHarness(t)
	h.runner.always("install --id Valve.Steam", runner.Result{ExitCode: hresult(0x8A150061)})
	h.runner.always("install --id Discord.Discord", runner.Result{ExitCode: hresult(0x8A15010D)})
	code := h.run(flow(pickC, pick(appSteam, appDiscord), "i")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.mustMatch(h.screen(), `Steam\s+Skipped\s+Already installed\.`)
	h.mustMatch(h.screen(), `Discord\s+Skipped\s+Installer reports that the app is already installed\.`)
}

func TestUnknownNativeFailureShowsExitCodeAndOutput(t *testing.T) {
	h := newHarness(t)
	h.runner.always("install --id Valve.Steam", runner.Result{ExitCode: 87, Output: "Unexpected installer error."})
	code := h.run(flow(pickC, pick(appSteam), "i", "n")...)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "Installation failed (0x00000057). Unexpected installer error.")
}

func TestEveryCommandAndItsOutputAndExitCodeIsInTheLogButNotOnTheScreen(t *testing.T) {
	h := newHarness(t)
	h.runner.always("install --id Valve.Steam", failDownload())
	h.run(flow(pickC, pick(appSteam), "i", "n")...)
	log := h.log()
	h.mustContain(log, "install --id Valve.Steam --exact")
	h.mustContain(log, "Exit code: 0x8A150008")
	h.mustContain(log, "Download failed: connection lost.")
	h.mustContain(log, "show --id Valve.Steam")
	// Raw output of successful commands stays out of the screen.
	h.mustNotContain(h.screen(), "Verified package installer")
	if !strings.Contains(log, "[2026-11-15 21:00:00] ") {
		t.Fatalf("log lines are not timestamped:\n%s", log)
	}
}

func TestChoosingAnotherKeyAfterTheDryRunExitsWithoutInstalling(t *testing.T) {
	h := newHarness(t)
	code := h.run(flow(pickC, nil, "x")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs = %v", got)
	}
	h.mustContain(h.log(), "Cancelled. No installations were requested.")
}

func TestDestinationFailureAfterTheDryRunReturnsToDiskSelectionWithANotice(t *testing.T) {
	h := newHarness(t)
	h.runner.when("list --id Valve.Steam", func(n int, c call) runner.Result {
		if n == 2 { // the destination check after "I"
			os.MkdirAll(filepath.Join(h.diskD, "Apps", "Steam"), 0o755)
		}
		return runner.Result{ExitCode: hresult(notInstalled)}
	})
	h.run(flow(pickD, pick(appSteam), "i", "esc")...)
	h.mustContain(strings.Join(h.term.Frames, "|"), "Destination already exists for a new installation: "+h.diskD+`Apps\Steam`)
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs = %v", got)
	}
	last := h.term.Screens[len(h.term.Screens)-1]
	h.mustContain(last, "STEP 1 / 3")
}

func TestDiskThatDisappearsBeforeInstallationReturnsToDiskSelection(t *testing.T) {
	h := newHarness(t)
	h.runner.when("list --id Valve.Steam", func(n int, c call) runner.Result {
		if n == 1 { // the dry run has passed its own disk check by now
			h.sys.disks = h.sys.disks[:1]
		}
		return runner.Result{ExitCode: hresult(notInstalled)}
	})
	h.run(flow(pickD, pick(appSteam), "i", "esc")...)
	h.mustContain(strings.Join(h.term.Frames, "|"), "The selected disk is no longer available.")
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs = %v", got)
	}
}

func TestUnwritableDestinationParentReturnsToDiskSelection(t *testing.T) {
	h := newHarness(t)
	// The dry run sees no "Apps" yet; before installation "Apps" becomes a file.
	h.runner.when("list --id Valve.Steam", func(n int, c call) runner.Result {
		if n == 2 {
			os.WriteFile(filepath.Join(h.diskD, "Apps"), []byte("x"), 0o644)
		}
		return runner.Result{ExitCode: hresult(notInstalled)}
	})
	h.run(flow(pickD, pick(appSteam), "i", "esc")...)
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs = %v", got)
	}
	h.mustContain(h.term.Screens[len(h.term.Screens)-1], "STEP 1 / 3")
}

func TestSummaryScreenOfASuccessfulRun(t *testing.T) {
	h := newHarness(t)
	h.runner.always("list --id Valve.Steam", runner.Result{Output: "x"})
	h.run(flow(pickC, nil, "i")...)
	h.golden("summary", section(h.screen(), "Selected apps:", "ZZZ"))
}

func TestEachAppRunsInALiveStepDuringDryRunAndInstall(t *testing.T) {
	h := newHarness(t)
	code := h.run(flow(pickC, pick(appSteam, appDiscord), "i")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := []string{"[1/2] Steam", "[2/2] Discord", "[1/2] Steam", "[2/2] Discord"}
	if got := h.term.Steps; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("steps = %v, want %v", got, want)
	}
	// The scrollback still carries each app's lines in order.
	h.mustMatch(h.screen(), `(?s)Checking Steam\.\.\..*Steam: PASS.*Checking Discord\.\.\..*Discord: PASS`)
	h.mustMatch(h.screen(), `(?s)\[1/2\] Steam
Checking Steam\.\.\.
Installing Steam\.\.\.
.*Installed`)
}
