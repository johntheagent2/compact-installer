package installer_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/johntheagent2/compact-installer/internal/ui"
)

func TestDiskSelectionScreen(t *testing.T) {
	h := newHarness(t)
	if code := h.run("esc"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.golden("disk-selection", h.term.Lives[0])
}

func TestEscOnTheDiskScreenCancelsTheRunWithoutInstalling(t *testing.T) {
	h := newHarness(t)
	if code := h.run("esc"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.golden("cancelled", h.raw())
	h.mustContain(h.screen(), "No installations were requested.")
	h.mustContain(h.log(), "Cancelled. No installations were requested.")
	if len(h.runner.Calls) != 0 {
		t.Fatalf("commands ran: %v", h.runner.commands())
	}
}

func TestDiskCursorWrapsAndStartsOnC(t *testing.T) {
	h := newHarness(t)
	h.run("up", "up", "esc")
	// Two Up presses from C on a two-disk list land back on C.
	h.mustContain(h.term.Lives[0], `▸ C:\  Windows`)
	h.mustMatch(h.term.Lives[0], `\n\s+`+regexp.QuoteMeta(h.diskD)+`  Data\s+500\.0 GB free · `+regexp.QuoteMeta(h.diskD)+`Apps\\<app>`)
}

func TestDiskCUsesAppDefaultsAndOtherDisksUseAppsFolderOnlyWhereSupported(t *testing.T) {
	h := newHarness(t)
	code := h.run(flow(pickD, pick(appSteam, appDiscord, appNotepad), "i")...)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, h.screen())
	}
	installs := h.runner.installs()
	if len(installs) != 3 {
		t.Fatalf("installs = %v", installs)
	}
	h.mustContain(installs[0], "--location "+h.diskD+`Apps\Steam`)
	if strings.Contains(installs[1], "--location") {
		t.Fatalf("Discord ignores custom locations: %s", installs[1])
	}
	h.mustContain(installs[2], "--location "+h.diskD+`Apps\Notepad++`)
	if _, err := os.Stat(filepath.Join(h.diskD, "Apps", "Steam")); err == nil {
		t.Fatal("the app folder itself must be left to the installer")
	}
	leftovers, _ := filepath.Glob(filepath.Join(h.diskD, "Apps", "*.tmp"))
	if len(leftovers) != 0 {
		t.Fatalf("write probe was not removed: %v", leftovers)
	}
}

func TestChoosingCAfterAnotherDiskReturnsToAppDefaults(t *testing.T) {
	h := newHarness(t)
	// D, then Esc back from the app list, then C.
	code := h.run(join(pickD, keys("esc"), pickC, pick(appSteam), keys("enter", "enter", "i"))...)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, h.screen())
	}
	if got := h.runner.installs(); len(got) != 1 || strings.Contains(got[0], "--location") {
		t.Fatalf("installs = %v", got)
	}
}

func TestAppSelectionScreenAndKeys(t *testing.T) {
	h := newHarness(t)
	// Defaults, then toggle Everything on with the keyboard, deselect all, select all.
	h.run(join(pickC, keys("down", "down", "space"), keys("esc"), keys("esc"))...)
	h.golden("app-selection", h.term.Lives[1])
	h.mustContain(h.term.Lives[1], "▸ ◻ Notepad++") // Space toggled it off
}

func TestAppKeysUpDownSpaceAllNone(t *testing.T) {
	h := newHarness(t)
	h.run(join(pickC, keys("a", "esc"), pickC, keys("d", "esc"), keys("esc"))...)
	h.mustContain(h.term.Lives[1], "10 of 10")
	h.mustContain(h.term.Lives[3], "0 of 10")
}

func TestEnterWithNothingSelectedExplainsAndStays(t *testing.T) {
	h := newHarness(t)
	h.run(join(pickC, keys("d", "enter", "esc", "esc"))...)
	h.mustContain(strings.Join(h.term.Frames, "|"), "Select at least one app, or press Esc to cancel.")
}

func TestEverySelectionRunStartsFromTheCatalogDefaults(t *testing.T) {
	h := newHarness(t)
	h.run(join(pickC, keys("esc", "esc"))...)
	h.run(join(pickC, keys("esc", "esc"))...)
	for _, want := range []string{"◼ Steam", "◼ Discord", "◼ Notepad++", "◼ UniKey", "◼ 7-Zip", "◻ Everything", "◻ VLC", "◻ PowerToys", "◻ Claude Code", "◻ Node.js"} {
		h.mustContain(h.term.Lives[1], want)
	}
}

func TestReviewScreenListsDestinationsAndNothingRunsBeforeConfirmation(t *testing.T) {
	h := newHarness(t)
	h.run(join(pickD, keys("enter", "esc", "esc", "esc"))...)
	h.golden("review", h.term.Lives[2])
	if len(h.runner.Calls) != 0 {
		t.Fatalf("commands ran before the dry run: %v", h.runner.commands())
	}
}

func TestEscOnReviewReturnsToDiskSelectionAndOtherKeysReturnToTheList(t *testing.T) {
	h := newHarness(t)
	// Review -> other key -> list again -> review -> Esc -> disk screen -> Esc
	h.run(join(pickC, keys("enter", "x", "enter", "esc", "esc"))...)
	var kinds []string
	for _, s := range h.term.Lives {
		s = ui.Strip(s)
		switch {
		case strings.Contains(s, "Where should new apps go?"):
			kinds = append(kinds, "disk")
		case strings.Contains(s, "Choose what to install"):
			kinds = append(kinds, "apps")
		case strings.Contains(s, "Ready for a dry run"):
			kinds = append(kinds, "review")
		}
	}
	if got := strings.Join(kinds, ","); got != "disk,apps,review,apps,review,disk" {
		t.Fatalf("screens = %s", got)
	}
}

func TestSkillSelectionAppearsOnlyForClaudeCode(t *testing.T) {
	h := newHarness(t)
	h.run(join(pickC, pick(appSteam), keys("enter", "esc", "esc"))...)
	for _, s := range h.term.Lives {
		h.mustNotContain(s, "Claude Code skills")
	}
}

func TestSkillSelectionScreen(t *testing.T) {
	h := newHarness(t)
	h.run(join(pickC, pick(appClaude), keys("enter", "down", "esc", "esc", "esc"))...)
	h.golden("skill-selection", h.term.Lives[2])
}

func TestSkillScreenKeysTicksAreKeptAndZeroSkillsIsAllowed(t *testing.T) {
	h := newHarness(t)
	code := h.run(join(pickC, pick(appClaude),
		keys("enter", "d", "enter"), // skills: deselect all, continue
		keys("esc"),                 // review: back to disks -> Esc here is "back"
		keys("esc"))...)
	_ = code
	skills := h.term.Lives[2]
	h.mustContain(skills, "0 of 5")
	// Come back: ticks were kept while changing selection (not reset to skills.json).
	h2 := newHarness(t)
	h2.run(join(pickC, pick(appClaude), keys("enter", "d", "enter", "x", "enter"), keys("esc", "esc", "esc"))...)
	var skillScreens []string
	for _, s := range h2.term.Lives {
		if strings.Contains(ui.Strip(s), "Claude Code skills") {
			skillScreens = append(skillScreens, s)
		}
	}
	if len(skillScreens) != 2 || !strings.Contains(skillScreens[1], "0 of 5") {
		t.Fatalf("ticks were not kept:\n%v", skillScreens)
	}
}

func TestSkillScreenToggleAllAndEscBackToApps(t *testing.T) {
	h := newHarness(t)
	h.run(join(pickC, pick(appClaude), keys("enter", "d", "space", "a", "esc", "esc", "esc"))...)
	skills := h.term.Lives[2]
	h.mustContain(skills, "5 of 5")
	h.mustContain(skills, "acme/one")
	h.mustContain(skills, "acme/two")
	// Esc returned to the app list.
	h.mustContain(h.term.Lives[3], "Choose what to install")
}

func TestInvalidSkillCatalogIsReportedOnTheAppScreen(t *testing.T) {
	h := newHarness(t)
	mustWrite(t, filepath.Join(h.setupDir(), "skills.json"), `{ "schemaVersion": 9 }`)
	h.run(join(pickC, pick(appClaude), keys("enter", "esc", "esc"))...)
	h.mustContain(strings.Join(h.term.Frames, "|"), "Claude setup: skills.json: schemaVersion must be 1.")
	for _, s := range h.term.Lives {
		h.mustNotContain(s, "Claude Code skills")
	}
}
