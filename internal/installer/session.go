package installer

import (
	"fmt"
	"strings"

	"github.com/johntheagent2/compact-installer/internal/catalog"
	"github.com/johntheagent2/compact-installer/internal/claudesetup"
	"github.com/johntheagent2/compact-installer/internal/winget"
)

type result struct{ ID, Name, Status, Detail string }

func (in *installer) installApp(app *catalog.App) result {
	r := result{ID: app.ID, Name: app.Name, Status: "Failed"}
	defer func() {
		in.log.LogOnly(fmt.Sprintf("%s: %s. %s", r.Name, r.Status, r.Detail))
	}()
	in.log.Message("Checking " + app.Name + "...")
	c := in.client()
	q, err := c.List(app.ID)
	if err != nil {
		r.Detail = err.Error()
		return r
	}
	if q.Code == winget.CodeOK {
		r.Status, r.Detail = "Skipped", "Already installed."
		return r
	}
	if q.Code != winget.CodeNoInstalled {
		r.Detail = fmt.Sprintf("Could not check installed apps (%s). %s", winget.CodeText(q.Code), q.Output)
		return r
	}
	in.log.Message("Installing " + app.Name + "...")
	inst, err := c.Install(app.ID, app.Version, app.Architecture, app.Location)
	if err != nil {
		r.Detail = err.Error()
		return r
	}
	switch inst.Code {
	case winget.CodeOK:
		r.Status, r.Detail = "Installed", "Installation completed."
	case winget.CodeRestartRequired:
		r.Status, r.Detail = "Installed", "Restart Windows to finish installation."
	case winget.CodeAlreadyInstalled:
		r.Status, r.Detail = "Skipped", "Already installed."
	case winget.CodeInstallerSaysHas:
		r.Status, r.Detail = "Skipped", "Installer reports that the app is already installed."
	default:
		r.Detail = fmt.Sprintf("Installation failed (%s). %s", winget.CodeText(inst.Code), inst.Output)
	}
	return r
}

func (in *installer) writeSummary(results []result) {
	in.log.Message("")
	in.log.Message("Installation summary")
	for _, r := range results {
		detail := r.Detail
		if r.Status == "Failed" {
			detail = "See failure details below."
		}
		in.log.Message(fmt.Sprintf("  %-12s %-9s %s", r.Name, r.Status, detail))
	}
	var failed []result
	for _, r := range results {
		if r.Status == "Failed" {
			failed = append(failed, r)
		}
	}
	if len(failed) > 0 {
		in.log.Message("Failed apps:")
		for _, r := range failed {
			in.log.Message(fmt.Sprintf("  %s (%s): %s", r.Name, r.ID, r.Detail))
		}
	}
	in.log.Message("Log: " + in.log.Path)
}

func (in *installer) writeSetupSummary(warnings []claudesetup.Warning) {
	in.log.Message("Claude setup applied.")
	if len(warnings) > 0 {
		in.log.Message("Setup warnings:")
		for _, w := range warnings {
			in.log.Message("  " + w.Message)
			if w.Detail != "" {
				in.log.LogOnly("    " + strings.Join(strings.Split(strings.ReplaceAll(w.Detail, "\r\n", "\n"), "\n"), " | "))
			}
		}
	}
	in.log.Message("Run `claude` and sign in.")
	in.log.Message("Log: " + in.log.Path)
}

func statusStyle(status string) string {
	switch status {
	case "Installed":
		return green.Render("  " + status)
	case "Skipped":
		return yellow.Render("  " + status)
	}
	return red.Render("  " + status)
}

func (in *installer) installSession(apps []*catalog.App) ([]result, error) {
	results := map[string]result{}
	pending := apps
	for len(pending) > 0 {
		for i, app := range pending {
			in.log.Print(cyan.Render(fmt.Sprintf("[%d/%d] %s", i+1, len(pending), app.Name)))
			r := in.installApp(app)
			results[app.ID] = r
			in.log.Print(statusStyle(r.Status))
		}
		var ordered, failed []result
		for _, a := range apps {
			ordered = append(ordered, results[a.ID])
			if results[a.ID].Status == "Failed" {
				failed = append(failed, results[a.ID])
			}
		}
		in.writeSummary(ordered)
		if len(failed) == 0 {
			break
		}
		key, err := in.keyPrompt(fmt.Sprintf("\nRetry %d failed app(s)? [y/N]\n", len(failed)))
		if err != nil {
			return nil, err
		}
		if key != "y" {
			break
		}
		in.log.Message("Retrying failed apps...")
		var next []*catalog.App
		for _, a := range apps {
			if results[a.ID].Status == "Failed" {
				next = append(next, a)
			}
		}
		pending = next
	}
	// Apply once, after any retries, so a retried Node.js is in place for the skills installer.
	if c, ok := results[claudeCodeID]; ok && (c.Status == "Installed" || c.Status == "Skipped") {
		in.log.Message("Applying Claude setup...")
		warnings, err := claudesetup.Apply(in.setupDir, in.env.ProfileDir, in.skills, in.run, in.env.Now())
		if err != nil {
			warnings = []claudesetup.Warning{{Message: "Claude setup could not be applied.", Detail: err.Error()}}
		}
		in.writeSetupSummary(warnings)
	}
	var out []result
	for _, a := range apps {
		out = append(out, results[a.ID])
	}
	return out, nil
}
