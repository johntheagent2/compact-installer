package installer_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johntheagent2/compact-installer/internal/runner"
)

// claudeRun installs Claude Code (Node.js is added automatically) and answers the prompts.
func claudeRun(h *harness, rest ...string) int {
	return h.run(claudeFlow(pickC, pick(appClaude), rest...)...)
}

func (h *harness) toolCalls() []string {
	var out []string
	for _, c := range h.runner.Calls {
		if c.Name == "claude" || c.Name == "npx" {
			out = append(out, c.String())
		}
	}
	return out
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestClaudeSetupWritesFilesWithTheTargetProfileAndBacksUpOnlyOverwrittenFiles(t *testing.T) {
	h := newHarness(t)
	mustWrite(t, filepath.Join(h.claudeDir(), "CLAUDE.md"), "my old instructions")
	mustWrite(t, filepath.Join(h.claudeDir(), ".credentials.json"), "secret-bytes")
	mustWrite(t, filepath.Join(h.profile, ".claude.json"), "account-bytes")
	if code := claudeRun(h, "i"); code != 0 {
		t.Fatalf("exit %d\n%s", code, h.screen())
	}
	if got := read(t, filepath.Join(h.claudeDir(), "CLAUDE.md")); got != "Home is "+h.profile+"\n" {
		t.Fatalf("CLAUDE.md = %q", got)
	}
	settings := read(t, filepath.Join(h.claudeDir(), "settings.json"))
	h.mustContain(settings, `node \"`+strings.ReplaceAll(h.profile, `\`, `/`)+`/.claude/statusline.js\"`)
	h.mustContain(settings, strings.ReplaceAll(h.profile, `\`, `\\`)+`\\.claude`)
	if got := read(t, filepath.Join(h.claudeDir(), "agents", "worker.md")); got != "worker" {
		t.Fatalf("agent = %q", got)
	}
	backups, _ := filepath.Glob(filepath.Join(h.claudeDir(), "backups", "compact-installer-*"))
	if len(backups) != 1 || !strings.HasPrefix(filepath.Base(backups[0]), "compact-installer-20261115-210000-123") {
		t.Fatalf("backups = %v", backups)
	}
	entries, _ := os.ReadDir(backups[0])
	if len(entries) != 1 || entries[0].Name() != "CLAUDE.md" {
		t.Fatalf("backup contents = %v", entries)
	}
	if got := read(t, filepath.Join(backups[0], "CLAUDE.md")); got != "my old instructions" {
		t.Fatalf("backup = %q", got)
	}
	if got := read(t, filepath.Join(h.claudeDir(), ".credentials.json")); got != "secret-bytes" {
		t.Fatal("credentials were touched")
	}
	if got := read(t, filepath.Join(h.profile, ".claude.json")); got != "account-bytes" {
		t.Fatal("account state was touched")
	}
}

func TestClaudeSetupInstallsPluginsThenOneSkillsInstallerPerSourceWithTelemetryOff(t *testing.T) {
	h := newHarness(t)
	if code := claudeRun(h, "i"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := []string{
		"claude plugin marketplace add acme/m1",
		"claude plugin install alpha",
		"claude plugin install beta",
		"claude plugin marketplace add https://example.com/m2.git",
		"claude plugin install gamma",
		"npx -y skills add acme/one -g -a claude-code -s s1 s2 -y",
		"npx -y skills add acme/three -g -a claude-code -s u1 -y",
	}
	if got := h.toolCalls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("tool calls =\n%s", strings.Join(got, "\n"))
	}
	for _, c := range h.runner.Calls {
		switch c.Name {
		case "npx":
			if strings.Join(c.Env, ",") != "DO_NOT_TRACK=1,DISABLE_TELEMETRY=1" {
				t.Fatalf("npx env = %v", c.Env)
			}
		case "claude":
			if len(c.Env) != 0 {
				t.Fatalf("claude env = %v", c.Env)
			}
		}
	}
	h.mustContain(h.log(), "Claude setup applied.")
	h.mustContain(h.log(), "Run `claude` and sign in.")
	h.mustContain(h.screen(), "Claude setup applied")
	h.mustContain(h.screen(), "Next: run claude and sign in.")
}

func TestClaudeSetupAppliesOnlyAfterNodeAndClaudeAreInstalled(t *testing.T) {
	h := newHarness(t)
	claudeRun(h, "i")
	cmds := h.runner.commands()
	firstTool := -1
	lastInstall := -1
	for i, c := range cmds {
		if strings.HasPrefix(c, "winget install ") {
			lastInstall = i
		}
		if firstTool < 0 && (strings.HasPrefix(c, "claude ") || strings.HasPrefix(c, "npx ")) {
			firstTool = i
		}
	}
	if firstTool < lastInstall || firstTool < 0 {
		t.Fatalf("setup commands ran before installation finished: %v", cmds)
	}
}

func TestOnlyTickedSkillsAreInstalledAndNoInstallerRunsWhenNoneAreTicked(t *testing.T) {
	h := newHarness(t)
	h.run(join(pickC, pick(appClaude), keys("enter", "d", "space", "enter", "enter", "i"))...)
	got := h.toolCalls()
	var npx []string
	for _, c := range got {
		if strings.HasPrefix(c, "npx") {
			npx = append(npx, c)
		}
	}
	if len(npx) != 1 || npx[0] != "npx -y skills add acme/one -g -a claude-code -s s1 -y" {
		t.Fatalf("npx calls = %v", npx)
	}

	none := newHarness(t)
	none.run(join(pickC, pick(appClaude), keys("enter", "d", "enter", "enter", "i"))...)
	for _, c := range none.toolCalls() {
		if strings.HasPrefix(c, "npx") {
			t.Fatalf("no skill is ticked, yet: %s", c)
		}
	}
	none.mustContain(none.log(), "Claude setup applied.")
}

func TestFailingPluginOrSkillSourceIsAWarningAndTheRunContinues(t *testing.T) {
	h := newHarness(t)
	h.runner.always("claude plugin install alpha", runner.Result{ExitCode: 1, Output: "Simulated failure: network unreachable."})
	h.runner.always("npx -y skills add acme/one", runner.Result{ExitCode: 1, Output: "Simulated failure: network unreachable.\nsecond line"})
	code := claudeRun(h, "i")
	if code != 0 {
		t.Fatalf("setup warnings must not change the exit code, got %d", code)
	}
	screen := h.screen()
	h.mustContain(screen, "! Plugin  alpha · could not be installed · exit 1")
	h.mustContain(screen, "! Skills  acme/one · could not be installed · exit 1")
	h.mustContain(screen, "✔ Plugin  beta")
	h.mustContain(screen, "2 setup warnings")
	h.mustNotContain(screen, "network unreachable")
	log := h.log()
	h.mustContain(log, "Setup warnings:")
	h.mustContain(log, "  Plugin alpha could not be installed (exit 1).")
	h.mustContain(log, "  Skills from acme/one could not be installed (exit 1).")
	h.mustContain(log, "    Simulated failure: network unreachable. | second line")
	h.mustContain(strings.Join(h.toolCalls(), "\n"), "npx -y skills add acme/three")
	h.mustContain(strings.Join(h.toolCalls(), "\n"), "claude plugin install beta")
}

func TestFailingMarketplaceSkipsItsPluginsButNotTheNextMarketplace(t *testing.T) {
	h := newHarness(t)
	h.runner.always("claude plugin marketplace add acme/m1", runner.Result{ExitCode: 2, Output: "no such repo"})
	claudeRun(h, "i")
	calls := strings.Join(h.toolCalls(), "\n")
	h.mustNotContain(calls, "plugin install alpha")
	h.mustContain(calls, "plugin install gamma")
	h.mustContain(h.screen(), "! Plugin  alpha · marketplace acme/m1 could not be added · exit 2")
	h.mustContain(h.log(), "Plugin marketplace acme/m1 could not be added (exit 2).")
}

func TestMissingClaudeAndNpxAreWarningsButFilesAreStillWritten(t *testing.T) {
	h := newHarness(t)
	missing := runner.Result{ExitCode: -1, Err: fmt.Errorf("%w: tool", runner.ErrNotFound)}
	h.runner.always("claude ", missing)
	h.runner.always("npx ", missing)
	code := claudeRun(h, "i")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	screen := h.screen()
	for _, want := range []string{
		"! Plugin  alpha · claude not found",
		"! Plugin  beta · claude not found",
		"! Plugin  gamma · claude not found",
		"! Skills  acme/one · npx not found",
		"! Skills  acme/three · npx not found",
	} {
		h.mustContain(screen, want)
	}
	for _, want := range []string{
		"Plugin alpha not installed: claude was not found.",
		"Skills from acme/one not installed: npx was not found.",
	} {
		h.mustContain(h.log(), want)
	}
	if _, err := os.Stat(filepath.Join(h.claudeDir(), "CLAUDE.md")); err != nil {
		t.Fatal("setup files were not written")
	}
}

func TestClaudeSetupIsAppliedWhenClaudeCodeWasAlreadyInstalled(t *testing.T) {
	h := newHarness(t)
	h.runner.always("list --id Anthropic.ClaudeCode", runner.Result{Output: "Already installed"})
	if code := claudeRun(h, "i"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.mustMatch(h.screen(), `↷ Claude Code\s+already installed`)
	if len(h.toolCalls()) == 0 {
		t.Fatal("the Claude setup was not applied")
	}
}

func TestClaudeSetupIsNotAppliedWhenClaudeCodeFailed(t *testing.T) {
	h := newHarness(t)
	h.runner.always("install --id Anthropic.ClaudeCode", failDownload())
	code := claudeRun(h, "i", "n")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if got := h.toolCalls(); len(got) != 0 {
		t.Fatalf("setup ran: %v", got)
	}
	if _, err := os.Stat(filepath.Join(h.claudeDir(), "CLAUDE.md")); err == nil {
		t.Fatal("files were written")
	}
	h.mustNotContain(h.screen(), "sign in")
}

func TestClaudeSetupIsAppliedOnceAfterASuccessfulRetryOfClaudeCode(t *testing.T) {
	h := newHarness(t)
	h.runner.when("install --id Anthropic.ClaudeCode", func(n int, c call) runner.Result {
		if n == 1 {
			return failDownload()
		}
		return okResult()
	})
	code := claudeRun(h, "i", "y")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if n := len(h.runner.matching("claude plugin marketplace add acme/m1")); n != 1 {
		t.Fatalf("setup applied %d times", n)
	}
}

func TestClaudeSetupWaitsForARetriedNodeBeforeInstallingSkills(t *testing.T) {
	h := newHarness(t)
	h.runner.when("install --id OpenJS.NodeJS.LTS", func(n int, c call) runner.Result {
		if n == 1 {
			return failDownload()
		}
		return okResult()
	})
	code := claudeRun(h, "i", "y")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	cmds := h.runner.commands()
	secondNode, firstTool := -1, -1
	nodeInstalls := 0
	for i, c := range cmds {
		if strings.Contains(c, "install --id OpenJS.NodeJS.LTS") {
			nodeInstalls++
			secondNode = i
		}
		if firstTool < 0 && strings.HasPrefix(c, "claude ") {
			firstTool = i
		}
	}
	if nodeInstalls != 2 || secondNode > firstTool {
		t.Fatalf("node installs = %d, order: %v", nodeInstalls, cmds)
	}
}

func TestClaudeSetupIsAppliedOnceWhenTheUserDeclinesToRetryAnotherFailedApp(t *testing.T) {
	h := newHarness(t)
	h.runner.always("install --id OpenJS.NodeJS.LTS", failDownload())
	code := claudeRun(h, "i", "n")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if n := len(h.runner.matching("claude plugin marketplace add acme/m1")); n != 1 {
		t.Fatalf("setup applied %d times", n)
	}
	log := h.log()
	last := log[strings.LastIndex(log, "Claude setup applied."):]
	h.mustContain(last, "Run `claude` and sign in.")
}

func TestAnApplyStepThatThrowsIsASetupWarningNotAFailedRun(t *testing.T) {
	h := newHarness(t)
	h.runner.when("install --id Anthropic.ClaudeCode", func(int, call) runner.Result {
		os.Remove(filepath.Join(h.setupDir(), "plugins.json"))
		return okResult()
	})
	code := claudeRun(h, "i")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	h.mustContain(h.screen(), "Claude setup could not be applied")
	h.mustContain(h.log(), "Claude setup could not be applied.")
	h.mustContain(h.log(), "Claude setup is missing plugins.json.")
}

func TestClaudeSetupIsNotAppliedWhenClaudeCodeIsNotSelected(t *testing.T) {
	h := newHarness(t)
	h.run(flow(pickC, pick(appSteam), "i")...)
	if got := h.toolCalls(); len(got) != 0 {
		t.Fatalf("setup ran: %v", got)
	}
	h.mustNotContain(h.screen(), "Claude setup")
}
