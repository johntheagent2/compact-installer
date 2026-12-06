package installer_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/johntheagent2/compact-installer/internal/fakebin"
	"github.com/johntheagent2/compact-installer/internal/runner"
)

// One full install flow with the real command runner against the fake winget program.
func TestFullFlowWithTheRealRunnerAndFakeWinGet(t *testing.T) {
	fakes := fakebin.Build(t)
	h := newHarness(t)
	calls := filepath.Join(t.TempDir(), "calls.txt")
	t.Setenv("COMPACT_TEST_CALLS", calls)
	t.Setenv("COMPACT_TEST_SCENARIO", "mixed") // Steam installed, Discord fails
	h.sys.candidates = []string{fakes.Winget()}
	h.override = runner.Exec{}

	code := h.run(flow(pickC, pick(appSteam, appDiscord, appNotepad), "i", "n")...)
	if code != 1 {
		t.Fatalf("exit %d\n%s", code, h.screen())
	}
	h.mustMatch(h.screen(), `↷ Steam\s+already installed`)
	h.mustMatch(h.screen(), `✘ Discord\s+failed`)
	h.mustMatch(h.screen(), `✔ Notepad\+\+\s+installed`)
	log := h.log()
	// stderr, the negative HRESULT and ANSI-free UTF-8 output reach the log.
	h.mustContain(log, "Download failed: connection lost.")
	h.mustContain(log, "Exit code: 0x8A150008")
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	h.mustContain(text, "install --id Discord.Discord --exact --source winget --silent --no-upgrade")
	h.mustNotContain(text, "install --id Valve.Steam")
}

func TestFullClaudeSetupFlowWithTheRealRunnerAndFakeTools(t *testing.T) {
	fakes := fakebin.Build(t)
	h := newHarness(t)
	calls := filepath.Join(t.TempDir(), "calls.txt")
	t.Setenv("COMPACT_TEST_CALLS", calls)
	t.Setenv("COMPACT_TEST_SCENARIO", "success")
	t.Setenv("COMPACT_TEST_FAIL", "acme/one")
	h.sys.candidates = []string{fakes.Winget()}
	h.override = runner.Exec{PathSources: func() (string, string) { return "", fakes.Path }}

	code := claudeRun(h, "i")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, h.screen())
	}
	data, _ := os.ReadFile(calls)
	text := string(data)
	h.mustContain(text, "claude plugin marketplace add acme/m1 | DO_NOT_TRACK= DISABLE_TELEMETRY=")
	h.mustContain(text, "npx -y skills add acme/three -g -a claude-code -s u1 -y | DO_NOT_TRACK=1 DISABLE_TELEMETRY=1")
	h.mustContain(h.screen(), "! Skills  acme/one · could not be installed · exit 1")
	h.mustContain(h.log(), "Skills from acme/one could not be installed (exit 1).")
	h.mustContain(h.log(), "Simulated failure: network unreachable.")
	if os.Getenv("DO_NOT_TRACK") == "1" {
		t.Fatal("telemetry variable leaked into the process")
	}
}
