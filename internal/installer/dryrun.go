package installer

import (
	"errors"
	"fmt"
	"strings"

	"github.com/johntheagent2/compact-installer/internal/catalog"
	"github.com/johntheagent2/compact-installer/internal/claudesetup"
	"github.com/johntheagent2/compact-installer/internal/winget"
)

// dryRun checks every selected app (and the Claude setup) without running an installer.
func (in *installer) dryRun(apps []*catalog.App, disk string) (bool, error) {
	passed := true
	in.log.Message("DRY RUN - no app installers will run.")
	if !in.diskAvailable(disk) {
		in.log.Message("FAILED: Selected disk is unavailable.")
		passed = false
	}
	for i, app := range apps {
		lines, err := in.step(fmt.Sprintf("[%d/%d] %s", i+1, len(apps), app.Name), func() {
			in.log.Message("Checking " + app.Name + "...")
			if err := in.dryRunApp(app); err != nil {
				passed = false
				in.log.Message(app.Name + ": FAILED - " + err.Error())
			}
		})
		in.log.Print(strings.TrimSuffix(lines, "\n"))
		if err != nil {
			return false, err
		}
	}
	if hasApp(apps, claudeCodeID) {
		plan, err := claudesetup.BuildPlan(in.setupDir, in.claudeDir, in.skills)
		if err != nil {
			passed = false
			in.log.Message("Claude setup: FAILED - " + err.Error())
		} else {
			in.log.Message("Claude setup: PASS - files will be written to " + in.claudeDir)
			for _, f := range plan.Files {
				in.log.Message("  Write: " + f.Path)
			}
			for _, p := range plan.Backups {
				in.log.Message("  Back up: " + p)
			}
			for _, p := range plan.Plugins {
				in.log.Message(fmt.Sprintf("  Plugin: %s (%s)", p.Name, p.Source))
			}
			for _, g := range plan.Skills {
				in.log.Message(fmt.Sprintf("  Skills from %s: %s", g.Source, strings.Join(g.Names, ", ")))
			}
			if len(plan.Skills) == 0 {
				in.log.Message("  No skills selected.")
			}
		}
	}
	in.log.Message("Dry run log: " + in.log.Path)
	return passed, nil
}

func (in *installer) dryRunApp(app *catalog.App) error {
	c := in.client()
	pkg, err := c.Show(app.ID, app.Version, app.Architecture)
	if err != nil {
		return err
	}
	if pkg.Code != winget.CodeOK {
		return fmt.Errorf("Package check failed: %s. %s", winget.CodeText(pkg.Code), pkg.Output)
	}
	installed, err := c.IsInstalled(app.ID)
	var unexpected *winget.UnexpectedCodeError
	if errors.As(err, &unexpected) {
		return fmt.Errorf("Installed-app check failed: %s", unexpected.Out.Output)
	}
	if err != nil {
		return err
	}
	target := appTarget(app)
	if app.AddedFor != "" {
		target += " (added for " + app.AddedFor + ")"
	}
	if installed {
		in.log.Message(app.Name + ": PASS - already installed; will skip.")
		return nil
	}
	if app.Location != "" {
		if exists(app.Location) {
			return fmt.Errorf("Destination already exists: %s", app.Location)
		}
		for a := parentOf(app.Location); a != ""; a = parentOf(a) {
			if st, err := statPath(a); err == nil {
				if !st {
					return fmt.Errorf("Destination parent is not a folder: %s", a)
				}
				break
			}
		}
	}
	cmd := loggedCommand(winget.InstallArgs(app.ID, app.Version, app.Architecture, app.Location))
	in.log.Message(fmt.Sprintf("%s: PASS - %s", app.Name, target))
	in.log.Message(cmd)
	return nil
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
