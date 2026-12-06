package installer_test

import (
	"strings"
	"testing"

	"github.com/johntheagent2/compact-installer/internal/runner"
)

func okResult() runner.Result { return runner.Result{} }

func TestWorkingWinGetNeedsNoPreparation(t *testing.T) {
	h := newHarness(t)
	h.run(flow(pickC, pick(appSteam), "x")...)
	if got := h.runner.matching("powershell"); len(got) != 0 {
		t.Fatalf("PowerShell ran: %v", got)
	}
	if first := h.runner.commands()[0]; first != "winget --version" {
		t.Fatalf("first command = %q", first)
	}
}

func TestMissingWinGetOffersPreparationAndOtherKeysGoBack(t *testing.T) {
	h := newHarness(t)
	h.sys.candidates = nil
	code := h.run(flow(pickC, pick(appSteam), "x", "esc")...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "Prerequisite missing: working WinGet 1.9 or newer is required.")
	h.mustContain(h.screen(), "P: Prepare WinGet and retry | Any other key: change selection")
	if len(h.runner.Calls) != 0 {
		t.Fatalf("nothing may run without the user asking: %v", h.runner.commands())
	}
	// Any other key returned to disk selection.
	if last := h.term.Screens[len(h.term.Screens)-1]; !strings.Contains(last, "STEP 1 / 3") {
		t.Fatalf("expected the disk screen, got:\n%s", last)
	}
}

func TestWinGetOlderThan19IsTreatedAsMissing(t *testing.T) {
	h := newHarness(t)
	h.runner.always("winget --version", runner.Result{Output: "v1.8.1911"})
	h.run(flow(pickC, pick(appSteam), "x", "esc")...)
	h.mustContain(h.screen(), "Prerequisite missing")
}

func TestFirstWorkingWinGetCandidateIsUsed(t *testing.T) {
	h := newHarness(t)
	h.sys.candidates = []string{`C:\old\winget.exe`, `C:
ew\winget.exe`}
	h.runner.when(`C:\old\winget.exe --version`, func(int, call) runner.Result { return runner.Result{Output: "v1.7.0"} })
	h.run(flow(pickC, pick(appSteam), "x")...)
	if len(h.runner.callsTo(`C:
ew\winget.exe`)) < 2 {
		t.Fatalf("the working candidate was not used: %v", h.runner.commands())
	}
	if n := len(h.runner.callsTo(`C:\old\winget.exe`)); n != 1 {
		t.Fatalf("the old candidate should only be probed once, got %d calls", n)
	}
}

func TestPrepareWinGetRegistersAppInstallerFirst(t *testing.T) {
	h := newHarness(t)
	h.sys.candidates = nil
	h.runner.when("Add-AppxPackage", func(int, call) runner.Result {
		h.sys.candidates = []string{`C:\fake\winget.exe`}
		return okResult()
	})
	code := h.run(flow(pickC, pick(appSteam), "p", "x")...)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, h.screen())
	}
	ps := h.runner.matching("powershell")
	if len(ps) != 1 || !strings.Contains(ps[0], "Add-AppxPackage -RegisterByFamilyName -MainPackage Microsoft.DesktopAppInstaller_8wekyb3d8bbwe") {
		t.Fatalf("powershell calls = %v", ps)
	}
	h.mustContain(h.screen(), "Preparing WinGet...")
	h.mustContain(h.screen(), "DRY RUN")
}

func TestPrepareWinGetFallsBackToMicrosoftRepairForTheCurrentUser(t *testing.T) {
	h := newHarness(t)
	h.sys.candidates = nil
	h.runner.when("Add-AppxPackage", func(int, call) runner.Result { return runner.Result{ExitCode: 1, Output: "App Installer missing"} })
	h.runner.when("Repair-WinGetPackageManager", func(int, call) runner.Result {
		h.sys.candidates = []string{`C:\fake\winget.exe`}
		return okResult()
	})
	h.run(flow(pickC, pick(appSteam), "p", "x")...)
	ps := h.runner.matching("Repair-WinGetPackageManager")
	if len(ps) != 1 {
		t.Fatalf("repair calls = %v", ps)
	}
	for _, want := range []string{"Install-Module -Name Microsoft.WinGet.Client -Repository PSGallery -Scope CurrentUser", "Install-PackageProvider -Name NuGet -MinimumVersion 2.8.5.201 -Scope CurrentUser", "Repair-WinGetPackageManager -Latest -Force"} {
		h.mustContain(ps[0], want)
	}
	h.mustContain(h.log(), "App Installer registration: App Installer missing")
	h.mustContain(h.screen(), "DRY RUN")
}

func TestFailedPreparationStopsWithRecoveryMessage(t *testing.T) {
	h := newHarness(t)
	h.sys.candidates = nil
	h.runner.when("Add-AppxPackage", func(int, call) runner.Result { return runner.Result{ExitCode: 1, Output: "no"} })
	h.runner.when("Repair-WinGetPackageManager", func(int, call) runner.Result {
		return runner.Result{ExitCode: 1, Output: "Network unavailable"}
	})
	code := h.run(flow(pickC, pick(appSteam), "p")...)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "Installer stopped: Automatic WinGet setup failed: Network unavailable")
	h.mustContain(h.screen(), "https://apps.microsoft.com/detail/9nblggh4nns1")
	if got := h.runner.installs(); len(got) != 0 {
		t.Fatalf("installs ran: %v", got)
	}
}

func TestPreparationThatLeavesWinGetUnavailableIsNotSuccess(t *testing.T) {
	h := newHarness(t)
	h.sys.candidates = nil
	code := h.run(flow(pickC, pick(appSteam), "p")...)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "WinGet is still unavailable after setup")
}
