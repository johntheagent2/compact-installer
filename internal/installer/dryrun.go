package installer

import (
	"errors"
	"fmt"
	"strings"

	"github.com/johntheagent2/compact-installer/internal/catalog"
	"github.com/johntheagent2/compact-installer/internal/claudesetup"
	"github.com/johntheagent2/compact-installer/internal/ui"
	"github.com/johntheagent2/compact-installer/internal/winget"
)

type dryStatus int

const (
	dryPass dryStatus = iota
	drySkip
	dryFail
)

// dryLine is the screen line of one dry run check.
type dryLine struct {
	status dryStatus
	name   string
	text   string // the destination or the reason
	grey   string // grey detail after a pass
	hint   string // grey second line after a failure
}

// dryRun checks every selected app (and the Claude setup if Claude Code is selected) without
// running an installer. The screen gets one line per app; the log gets every check and command.
func (in *installer) dryRun(apps []*catalog.App, disk string) (bool, error) {
	var lines []dryLine
	in.log.LogOnly("DRY RUN - no app installers will run.")
	if !in.diskAvailable(disk) {
		in.log.LogOnly("FAILED: Selected disk is unavailable.")
		lines = append(lines, dryLine{status: dryFail, name: "Disk", text: disk + " is unavailable"})
	}
	for _, app := range apps {
		var line dryLine
		err := in.step(Live{Label: app.Name, Detail: "dry run"}, func() {
			in.log.LogOnly("Checking " + app.Name + "...")
			var ferr error
			line, ferr = in.dryRunApp(app)
			if ferr != nil {
				in.log.LogOnly(app.Name + ": FAILED - " + ferr.Error())
			}
		})
		if err != nil {
			return false, err
		}
		lines = append(lines, line)
	}
	if hasApp(apps, claudeCodeID) {
		lines = append(lines, in.dryRunClaudeSetup())
	}
	in.log.LogOnly("Dry run log: " + in.log.Path)

	problems, install, skip := 0, 0, 0
	var names []string
	for _, l := range lines {
		names = append(names, l.name)
		switch l.status {
		case dryFail:
			problems++
		case drySkip:
			skip++
		default:
			if l.name != claudeSetupName {
				install++
			}
		}
	}
	th := in.th
	if problems > 0 {
		in.print(th.Line(ui.Failed, "dry run", th.Red(ui.Count(problems, "problem"))+th.Grey(" "+ui.Dot+" installation blocked")))
	} else {
		in.print(th.Line(ui.OK, "dry run", th.Green("passed")+th.Grey(fmt.Sprintf(" %s %d to install, %d to skip", ui.Dot, install, skip))))
	}
	in.print("")
	w := widest(names)
	narrow := in.narrow()
	for _, l := range lines {
		switch l.status {
		case dryFail:
			in.print(in.itemRow(th.Red(ui.SymFailed), l.name, w, th.Red(l.text)))
			if l.hint != "" && !narrow {
				in.print(in.itemHint(w, l.hint))
			}
		case drySkip:
			in.print(in.itemRow(th.Yellow(ui.SymSkip), l.name, w, th.Grey("already installed, will skip")))
		default:
			text := l.text
			if l.grey != "" && !narrow {
				text += th.Grey(l.grey)
			}
			in.print(in.itemRow(th.Green(ui.SymDone), l.name, w, text))
		}
	}
	in.print("", in.logPath())
	return problems == 0, nil
}

const claudeSetupName = "Claude setup"

func (in *installer) dryRunClaudeSetup() dryLine {
	th := in.th
	plan, err := claudesetup.BuildPlan(in.setupDir, in.claudeDir, in.skills)
	if err != nil {
		in.log.LogOnly("Claude setup: FAILED - " + err.Error())
		return dryLine{status: dryFail, name: claudeSetupName, text: "setup is invalid", hint: firstLine(err.Error())}
	}
	in.log.LogOnly("Claude setup: PASS - files will be written to " + in.claudeDir)
	for _, f := range plan.Files {
		in.log.LogOnly("  Write: " + f.Path)
	}
	for _, p := range plan.Backups {
		in.log.LogOnly("  Back up: " + p)
	}
	for _, p := range plan.Plugins {
		in.log.LogOnly(fmt.Sprintf("  Plugin: %s (%s)", p.Name, p.Source))
	}
	skills := 0
	for _, g := range plan.Skills {
		in.log.LogOnly(fmt.Sprintf("  Skills from %s: %s", g.Source, strings.Join(g.Names, ", ")))
		skills += len(g.Names)
	}
	if len(plan.Skills) == 0 {
		in.log.LogOnly("  No skills selected.")
	}
	counts := []string{ui.Count(len(plan.Files), "file"), ui.Count(len(plan.Backups), "backup"), ui.Count(len(plan.Plugins), "plugin"), ui.Count(skills, "skill")}
	return dryLine{status: dryPass, name: claudeSetupName, text: th.Grey(strings.Join(counts, " "+ui.Dot+" "))}
}

// dryRunApp checks one app. The returned error carries the full text for the log; the line is
// what the screen shows.
func (in *installer) dryRunApp(app *catalog.App) (dryLine, error) {
	line := dryLine{name: app.Name, status: dryFail}
	fail := func(f *failure) (dryLine, error) {
		line.text, line.hint = f.Short, f.Hint
		return line, f
	}
	other := func(err error) (dryLine, error) {
		return fail(&failure{Short: firstLine(err.Error()), Detail: err.Error()})
	}
	c := in.client()
	pkg, err := c.Show(app.ID, app.Version, app.Architecture)
	if err != nil {
		return other(err)
	}
	if pkg.Code != winget.CodeOK {
		f := &failure{Detail: fmt.Sprintf("Package check failed: %s. %s", winget.CodeText(pkg.Code), pkg.Output)}
		if pkg.Code == winget.CodeNoInstalled {
			f.Short, f.Hint = "package not found", "check apps.json"
			if app.Version != "" {
				f.Short = "package version not found"
				f.Hint = strings.TrimSpace(app.Version+" "+app.Architecture) + " " + ui.Dot + " check apps.json"
			}
		} else if f.Short = firstLine(pkg.Output); f.Short == "" {
			f.Short = "package check failed " + ui.Dot + " " + winget.CodeText(pkg.Code)
		}
		return fail(f)
	}
	installed, err := c.IsInstalled(app.ID)
	var unexpected *winget.UnexpectedCodeError
	if errors.As(err, &unexpected) {
		return fail(&failure{Short: "installed-app check failed", Hint: firstLine(unexpected.Out.Output), Detail: "Installed-app check failed: " + unexpected.Out.Output})
	}
	if err != nil {
		return other(err)
	}
	target := "App default location" // the log keeps its wording
	if app.Location != "" {
		target = app.Location
	}
	if app.AddedFor != "" {
		target += " (added for " + app.AddedFor + ")"
	}
	if installed {
		in.log.LogOnly(app.Name + ": PASS - already installed; will skip.")
		line.status = drySkip
		return line, nil
	}
	if app.Location != "" {
		if exists(app.Location) {
			return fail(&failure{Short: "destination already exists", Hint: app.Location, Detail: "Destination already exists: " + app.Location})
		}
		for a := parentOf(app.Location); a != ""; a = parentOf(a) {
			if st, err := statPath(a); err == nil {
				if !st {
					return fail(&failure{Short: "destination parent is not a folder", Hint: a, Detail: "Destination parent is not a folder: " + a})
				}
				break
			}
		}
	}
	cmd := loggedCommand(winget.InstallArgs(app.ID, app.Version, app.Architecture, app.Location))
	in.log.LogOnly(fmt.Sprintf("%s: PASS - %s", app.Name, target))
	in.log.LogOnly(cmd)
	line.status = dryPass
	if app.Location != "" {
		line.text = app.Location
	} else {
		line.text = in.th.Grey("app default location")
	}
	if app.Version != "" || app.Architecture != "" {
		line.grey = " " + ui.Dot + " " + strings.TrimSpace(app.Version+" "+app.Architecture)
	}
	return line, nil
}

// loggedCommand renders a winget command line for the log. Values that may hold spaces (id,
// version, location) are always quoted; any other argument is quoted only if it has a space.
func loggedCommand(args []string) string {
	parts := []string{"winget"}
	for i, a := range args {
		if i > 0 {
			switch args[i-1] {
			case "--id", "--version", "--location":
				a = `"` + a + `"`
			default:
				if strings.Contains(a, " ") {
					a = `"` + a + `"`
				}
			}
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}
