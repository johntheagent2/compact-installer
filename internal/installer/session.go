package installer

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/johntheagent2/compact-installer/internal/catalog"
	"github.com/johntheagent2/compact-installer/internal/claudesetup"
	"github.com/johntheagent2/compact-installer/internal/ui"
	"github.com/johntheagent2/compact-installer/internal/winget"
)

// Status is the outcome of one app's installation.
type Status string

const (
	Installed Status = "Installed"
	Skipped   Status = "Skipped"
	Failed    Status = "Failed"
)

// result is one app's outcome. Detail is the full text for the log; the other fields feed the
// screen.
type result struct {
	ID, Name string
	Status   Status
	Detail   string
	Short    string // short failure reason for the screen
	Exit     string // exit code text of a failed WinGet command, if any
	Output   string // captured output of the failure
	Restart  bool   // installed, but Windows needs a restart
	Elapsed  time.Duration
}

func (in *installer) installApp(app *catalog.App) result {
	r := result{ID: app.ID, Name: app.Name, Status: Failed}
	defer func() {
		in.log.LogOnly(fmt.Sprintf("%s: %s. %s", r.Name, r.Status, r.Detail))
	}()
	in.log.LogOnly("Checking " + app.Name + "...")
	c := in.client()
	installed, err := c.IsInstalled(app.ID)
	if err != nil {
		r.Detail = err.Error()
		var unexpected *winget.UnexpectedCodeError
		if errors.As(err, &unexpected) {
			r.Short, r.Exit, r.Output = "installed-app check failed", winget.CodeText(unexpected.Out.Code), unexpected.Out.Output
		} else {
			r.Short, r.Output = firstLine(err.Error()), err.Error()
		}
		return r
	}
	if installed {
		r.Status, r.Detail = Skipped, "Already installed."
		return r
	}
	in.log.LogOnly("Installing " + app.Name + "...")
	inst, err := c.Install(app.ID, app.Version, app.Architecture, app.Location)
	if err != nil {
		r.Detail = err.Error()
		r.Short, r.Output = firstLine(err.Error()), err.Error()
		return r
	}
	switch inst.Code {
	case winget.CodeOK:
		r.Status, r.Detail = Installed, "Installation completed."
	case winget.CodeRestartRequired:
		r.Status, r.Detail, r.Restart = Installed, "Restart Windows to finish installation.", true
	case winget.CodeAlreadyInstalled:
		r.Status, r.Detail = Skipped, "Already installed."
	case winget.CodeInstallerSaysHas:
		r.Status, r.Detail = Skipped, "Installer reports that the app is already installed."
	default:
		r.Detail = fmt.Sprintf("Installation failed (%s). %s", winget.CodeText(inst.Code), inst.Output)
		r.Short, r.Exit, r.Output = "failed", winget.CodeText(inst.Code), inst.Output
	}
	return r
}

func (in *installer) writeSummary(results []result) {
	in.log.LogOnly("")
	in.log.LogOnly("Installation summary")
	for _, r := range results {
		detail := r.Detail
		if r.Status == Failed {
			detail = "See failure details below."
		}
		in.log.LogOnly(fmt.Sprintf("  %-12s %-9s %s", r.Name, r.Status, detail))
	}
	var failed []result
	for _, r := range results {
		if r.Status == Failed {
			failed = append(failed, r)
		}
	}
	if len(failed) > 0 {
		in.log.LogOnly("Failed apps:")
		for _, r := range failed {
			in.log.LogOnly(fmt.Sprintf("  %s (%s): %s", r.Name, r.ID, r.Detail))
		}
	}
	in.log.LogOnly("Log: " + in.log.Path)
}

func (in *installer) writeSetupSummary(warnings []claudesetup.Warning) {
	in.log.LogOnly("Claude setup applied.")
	if len(warnings) > 0 {
		in.log.LogOnly("Setup warnings:")
		for _, w := range warnings {
			in.log.LogOnly("  " + w.Message)
			if w.Detail != "" {
				in.log.LogOnly("    " + strings.Join(strings.Split(strings.ReplaceAll(w.Detail, "\r\n", "\n"), "\n"), " | "))
			}
		}
	}
	in.log.LogOnly("Run `claude` and sign in.")
	in.log.LogOnly("Log: " + in.log.Path)
}

// resultLine is the one scrollback line an app leaves behind.
func (in *installer) resultLine(r result, nameW int) string {
	th := in.th
	narrow := in.narrow()
	switch r.Status {
	case Installed:
		text := th.Grey("installed")
		if r.Restart {
			text = th.Grey("installed "+ui.Dot+" ") + th.Yellow("restart Windows to finish")
		}
		if !narrow {
			text += th.Grey(" " + ui.Dot + " " + ui.Elapsed(r.Elapsed))
		}
		return in.itemRow(th.Green(ui.SymDone), r.Name, nameW, text)
	case Skipped:
		return in.itemRow(th.Yellow(ui.SymSkip), r.Name, nameW, th.Grey("already installed"))
	}
	text := th.Red(r.Short)
	if r.Exit != "" && !narrow {
		text += th.Grey(" " + ui.Dot + " " + r.Exit)
	}
	return in.itemRow(th.Red(ui.SymFailed), r.Name, nameW, text)
}

// failedBlock is the red block that names each failed app with its id, exit code and output.
func (in *installer) failedBlock(failed []result) {
	th := in.th
	for _, r := range failed {
		in.print(th.Line(ui.Failed, "failed", ui.Fit(th.Bold(r.Name)+th.Grey(" ("+r.ID+")"), in.room())))
		if r.Exit != "" {
			in.print(ui.Body(th.Grey("exit " + r.Exit)))
		}
		shown := 0
		for _, l := range strings.Split(strings.ReplaceAll(r.Output, "\r\n", "\n"), "\n") {
			if l = strings.TrimSpace(l); l == "" {
				continue
			}
			if shown == 3 {
				break
			}
			in.print(ui.Body(th.Grey(ui.Fit(l, in.room()))))
			shown++
		}
		if shown == 0 && r.Exit == "" {
			in.print(ui.Body(th.Grey(ui.Fit(r.Short, in.room()))))
		}
	}
}

func (in *installer) installSession(apps []*catalog.App) ([]result, error) {
	th := in.th
	start := in.env.Now()
	nameW := widest(appNames(apps))
	results := map[string]result{}
	pending := apps
	in.print("", th.Line(ui.Active, "install", ""))
	for len(pending) > 0 {
		for i, app := range pending {
			var r result
			t0 := in.env.Now()
			err := in.step(Live{Label: app.Name, Detail: "installing", Done: i, Total: len(pending)}, func() { r = in.installApp(app) })
			if err != nil {
				return nil, err
			}
			r.Elapsed = in.since(t0)
			results[app.ID] = r
			in.print(in.resultLine(r, nameW))
		}
		var ordered, failed []result
		for _, a := range apps {
			ordered = append(ordered, results[a.ID])
			if results[a.ID].Status == Failed {
				failed = append(failed, results[a.ID])
			}
		}
		in.writeSummary(ordered)
		if len(failed) == 0 {
			break
		}
		in.failedBlock(failed)
		key, err := in.keyPrompt(th.Line(ui.Active, "retry", "Retry failed apps? "+th.Grey("(")+th.Teal("y")+th.Grey("/N)")))
		if err != nil {
			return nil, err
		}
		if key != "y" {
			break
		}
		in.log.LogOnly("Retrying failed apps...")
		var next []*catalog.App
		for _, a := range apps {
			if results[a.ID].Status == Failed {
				next = append(next, a)
			}
		}
		pending = next
		in.print("", th.Line(ui.Active, "install", th.Grey("retrying "+ui.Count(len(next), "failed app"))))
	}
	// Apply once, after any retries, so a retried Node.js is in place for the skills installer.
	setupRan, setupWarnings := false, 0
	if c, ok := results[claudeCodeID]; ok && (c.Status == Installed || c.Status == Skipped) {
		var err error
		if setupWarnings, err = in.applyClaudeSetup(); err != nil {
			return nil, err
		}
		setupRan = true
	}
	var out []result
	counts := map[Status]int{}
	for _, a := range apps {
		out = append(out, results[a.ID])
		counts[results[a.ID].Status]++
	}
	in.printDone(counts, setupWarnings, in.since(start), setupRan)
	return out, nil
}

func appNames(apps []*catalog.App) []string {
	var out []string
	for _, a := range apps {
		out = append(out, a.Name)
	}
	return out
}

// printDone ends the run: the counts, the total time, the log path and what to do next.
func (in *installer) printDone(counts map[Status]int, warnings int, took time.Duration, setupRan bool) {
	th := in.th
	parts := []string{th.Green(fmt.Sprintf("%d installed", counts[Installed]))}
	if n := counts[Skipped]; n > 0 {
		parts = append(parts, th.Yellow(fmt.Sprintf("%d skipped", n)))
	}
	if n := counts[Failed]; n > 0 {
		parts = append(parts, th.Red(fmt.Sprintf("%d failed", n)))
	}
	if warnings > 0 {
		parts = append(parts, th.Yellow(ui.Count(warnings, "setup warning")))
	}
	parts = append(parts, th.Grey(ui.Elapsed(took)))
	in.print("", th.Line(ui.OK, "done", strings.Join(parts, th.Grey(" "+ui.Dot+" "))), in.logPath())
	if setupRan {
		in.print("", ui.Body("Next: run "+th.Teal("claude")+" and sign in."))
	}
}

// applyClaudeSetup applies the Claude setup under a live step and shows what it did. It returns
// the number of setup warnings.
func (in *installer) applyClaudeSetup() (int, error) {
	th := in.th
	in.log.LogOnly("Applying Claude setup...")
	// The plan is only for the screen; it has to be built before Apply writes anything.
	plan, planErr := claudesetup.BuildPlan(in.setupDir, in.claudeDir, in.skills)
	var warnings []claudesetup.Warning
	var applyErr error
	now := in.env.Now()
	err := in.step(Live{Tag: "claude setup", Label: "Applying Claude setup"}, func() {
		warnings, applyErr = claudesetup.Apply(in.setupDir, in.env.ProfileDir, in.skills, in.run, now)
	})
	if err != nil {
		return 0, err
	}
	if applyErr != nil {
		warnings = []claudesetup.Warning{{Message: "Claude setup could not be applied.", Detail: applyErr.Error()}}
	}
	in.writeSetupSummary(warnings)
	if applyErr != nil {
		in.print(th.Line(ui.Needs, "claude setup", th.Yellow("Claude setup could not be applied")), ui.Body(th.Grey(ui.Fit(firstLine(applyErr.Error()), in.room()))))
		return len(warnings), nil
	}
	in.print(th.Line(ui.Done, "claude setup", th.Bold("Claude setup applied")), "")
	// The plan only lists the items; without it the setup was still applied.
	if planErr == nil {
		in.printSetupItems(plan, warnings, now)
	}
	return len(warnings), nil
}

func (in *installer) printSetupItems(plan *claudesetup.Plan, warnings []claudesetup.Warning, now time.Time) {
	th := in.th
	narrow := in.narrow()
	ok, bad := th.Green(ui.SymDone), th.Yellow(ui.SymNeeds)
	row := func(symbol, text, reason string) {
		if reason != "" && !narrow {
			text += th.Grey(" " + ui.Dot + " " + reason)
		}
		in.print(ui.Body(ui.Fit(symbol+" "+text, in.room())))
	}
	// the files written, with agents counted
	var files []string
	agents := 0
	for _, f := range plan.Files {
		if strings.Contains(f.Path, `\`) {
			agents++
		} else {
			files = append(files, f.Path)
		}
	}
	if agents > 0 {
		files = append(files, ui.Count(agents, "agent"))
	}
	row(ok, strings.Join(files, ", "), "")
	if len(plan.Backups) > 0 {
		row(ok, "Backed up "+ui.Count(len(plan.Backups), "file"), "")
		if !narrow {
			dir := claudesetup.BackupDir(in.claudeDir, now)
			if rel, err := filepath.Rel(in.env.ProfileDir, dir); err == nil {
				dir = rel
			}
			in.print(strings.Repeat(" ", ui.Indent+2) + th.Grey(ui.Fit(dir, in.room()-2)))
		}
	}
	for _, p := range plan.Plugins {
		sym, reason := ok, ""
		for _, w := range warnings {
			if w.Plugin == p.Name || (w.Marketplace != "" && w.Marketplace == p.Source) {
				sym, reason = bad, w.Reason
				break
			}
		}
		row(sym, "Plugin  "+p.Name, reason)
	}
	for _, g := range plan.Skills {
		sym, reason := ok, ""
		for _, w := range warnings {
			if w.Skills == g.Source {
				sym, reason = bad, w.Reason
				break
			}
		}
		text := "Skills  " + g.Source
		if sym == ok {
			text += th.Grey(" " + ui.Dot + " " + fmt.Sprint(len(g.Names)))
		}
		row(sym, text, reason)
	}
}
