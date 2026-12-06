package installer

import (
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
	for _, app := range apps {
		in.log.Message("Checking " + app.Name + "...")
		if err := in.dryRunApp(app); err != nil {
			passed = false
			in.log.Message(app.Name + ": FAILED - " + err.Error())
		}
	}
	if hasApp(apps, claudeCodeID) {
		plan, err := claudesetup.BuildPlan(in.setupDir, in.claude, in.skills)
		if err != nil {
			passed = false
			in.log.Message("Claude setup: FAILED - " + err.Error())
		} else {
			in.log.Message("Claude setup: PASS - files will be written to " + in.claude)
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
		return fmt.Errorf("Package verification failed: %s. %s", winget.CodeText(pkg.Code), pkg.Output)
	}
	installed, err := c.List(app.ID)
	if err != nil {
		return err
	}
	if installed.Code != winget.CodeOK && installed.Code != winget.CodeNoInstalled {
		return fmt.Errorf("Installed-app check failed: %s", installed.Output)
	}
	target := appTarget(app)
	if app.AddedFor != "" {
		target += " (added for " + app.AddedFor + ")"
	}
	if installed.Code == winget.CodeOK {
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
	cmd := fmt.Sprintf(`winget install --id "%s" --exact --source winget --silent --no-upgrade --accept-package-agreements --accept-source-agreements --disable-interactivity`, app.ID)
	if app.Version != "" {
		cmd += ` --version "` + app.Version + `"`
	}
	if app.Architecture != "" {
		cmd += " --architecture " + app.Architecture
	}
	if app.Location != "" {
		cmd += ` --location "` + app.Location + `"`
	}
	in.log.Message(fmt.Sprintf("%s: PASS - %s", app.Name, target))
	in.log.Message(cmd)
	return nil
}
