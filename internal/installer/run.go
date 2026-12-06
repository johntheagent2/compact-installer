package installer

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/johntheagent2/compact-installer/internal/catalog"
	"github.com/johntheagent2/compact-installer/internal/claudesetup"
	"github.com/johntheagent2/compact-installer/internal/runlog"
	"github.com/johntheagent2/compact-installer/internal/winget"
)

const claudeCodeID = "Anthropic.ClaudeCode"

type installer struct {
	env       Env
	log       *runlog.Log
	run       loggedRunner
	apps      []*catalog.App
	skills    []*claudesetup.SkillSource
	setupDir  string
	claudeDir string
	winget    string
}

// Run is the installer entry point. It returns the process exit code.
func Run(env Env) int {
	if len(env.Args) > 0 {
		if len(env.Args) == 1 && env.Args[0] == "--version" {
			fmt.Fprintln(env.Out, env.Version)
			return 0
		}
		fmt.Fprintln(env.Out, "Usage: compact-installer.exe [--version]")
		return 1
	}
	code := runInstaller(env)
	if env.System.OwnsConsole() && env.System.Interactive() {
		fmt.Fprintln(env.Out, "\nPress any key to exit")
		_, _ = env.Terminal.RunScreen(&keyScreen{})
	}
	return code
}

func runInstaller(env Env) int {
	log, err := runlog.New(env.ExeDir, env.Now, env.Out)
	if err != nil {
		fmt.Fprintln(env.Out, red.Render("No log could be created. Extract the installer into a folder you can write to."))
		return 1
	}
	defer log.Close()
	in := &installer{
		env: env, log: log,
		setupDir:  filepath.Join(env.ExeDir, "claude-setup"),
		claudeDir: filepath.Join(env.ProfileDir, ".claude"),
	}
	in.run = loggedRunner{inner: env.Runner, log: log}
	code, err := in.execute()
	if err != nil {
		msg := "Installer stopped: " + err.Error()
		if errors.Is(err, tea.ErrInterrupted) {
			msg = "Installer stopped: cancelled with Ctrl+C."
		}
		log.LogOnly(msg)
		log.Print(red.Render(msg))
		log.Print("Log: " + log.Path)
		return 1
	}
	return code
}

func (in *installer) screen(m tea.Model) error {
	_, err := in.env.Terminal.RunScreen(m)
	return err
}

// step runs work under a live area labelled label and returns the screen lines the work
// produced. They are held back while the live area shows, so the caller prints them afterwards
// and the history reads exactly as it would without a live area.
func (in *installer) step(label string, work func()) (string, error) {
	var buf bytes.Buffer
	restore := in.log.Divert(&buf)
	err := in.env.Terminal.RunStep(label, work)
	restore()
	return buf.String(), err
}

func (in *installer) keyPrompt(text string) (string, error) {
	k := &keyScreen{text: text}
	if err := in.screen(k); err != nil {
		return "", err
	}
	return k.Key, nil
}

func (in *installer) execute() (int, error) {
	info, err := in.env.System.OS()
	if err != nil {
		return 0, err
	}
	if info.Build < 22000 || info.ProductType != 1 || info.NativeArch != "amd64" {
		return 0, errors.New("This installer requires Windows 11 on an Intel/AMD 64-bit PC.")
	}
	if !in.env.System.Interactive() {
		return 0, errors.New("Open compact-installer.exe in an interactive Windows terminal; redirected input/output is not supported.")
	}
	in.apps, err = catalog.Load(filepath.Join(in.env.ExeDir, "apps.json"))
	if err != nil {
		return 0, err
	}

	var selection []*catalog.App
	notice := ""
	for {
		disk, err := in.chooseDisk(notice)
		notice = ""
		if err != nil {
			return 0, err
		}
		if disk == "" {
			break
		}
		setDestinations(in.apps, disk)
		selection, err = in.chooseApps(disk)
		if err != nil {
			return 0, err
		}
		if len(selection) == 0 {
			continue
		}
		in.winget = winget.Find(in.env.System.WinGetCandidates(), in.run, in.log.Message)
		if in.winget == "" {
			in.log.Message("Prerequisite missing: working WinGet 1.9 or newer is required.")
			key, err := in.keyPrompt("P: Prepare WinGet and retry | Any other key: change selection\n")
			if err != nil {
				return 0, err
			}
			if key != "p" {
				selection = nil
				continue
			}
			in.winget, err = winget.Prepare(in.env.System.WinGetCandidates, in.run, in.log.Message)
			if err != nil {
				return 0, err
			}
		}
		selection, err = in.addRequiredApps(selection)
		if err != nil {
			notice, selection = err.Error(), nil
			continue
		}
		verified, err := in.dryRun(selection, disk)
		if err != nil {
			return 0, err
		}
		if !verified {
			if _, err := in.keyPrompt(red.Render("Dry run failed. Installation blocked. Press a key to change selection.") + "\n"); err != nil {
				return 0, err
			}
			selection = nil
			continue
		}
		key, err := in.keyPrompt(green.Render("Dry run passed. I: Install | C: Change selection | Any other key: Exit") + "\n")
		if err != nil {
			return 0, err
		}
		if key == "c" {
			selection = nil
			continue
		}
		if key != "i" {
			selection = nil
			break
		}
		if err := in.testDestinations(selection, disk); err != nil {
			notice, selection = err.Error(), nil
			continue
		}
		break
	}

	if len(selection) == 0 {
		in.log.Message("Cancelled. No installations were requested.")
		in.log.Message("Log: " + in.log.Path)
		return 0, nil
	}
	var names []string
	for _, a := range selection {
		names = append(names, a.Name)
	}
	in.log.Message("Selected apps: " + strings.Join(names, ", "))
	results, err := in.installSession(selection)
	if err != nil {
		return 0, err
	}
	for _, r := range results {
		if r.Status == Failed {
			return 1, nil
		}
	}
	return 0, nil
}

func (in *installer) chooseDisk(notice string) (string, error) {
	disks, err := in.env.System.Disks()
	if err != nil {
		return "", err
	}
	if len(disks) == 0 {
		return "", errors.New("No local fixed disks with drive letters are available.")
	}
	s := newDiskScreen(disks, notice)
	if err := in.screen(s); err != nil {
		return "", err
	}
	return s.Chosen, nil
}

// chooseApps runs app selection, the skill screen and the review. It returns the selected apps
// when the user confirms the dry run, or nil to go back to disk selection.
func (in *installer) chooseApps(disk string) ([]*catalog.App, error) {
	pos, notice := 0, ""
	for {
		s := &appScreen{apps: in.apps, disk: disk, notice: notice, pos: pos}
		notice = ""
		if err := in.screen(s); err != nil {
			return nil, err
		}
		pos = s.pos
		if s.Back {
			return nil, nil
		}
		chosen := selectedApps(in.apps)
		if hasApp(chosen, claudeCodeID) {
			if in.skills == nil {
				groups, err := claudesetup.ReadSkillCatalog(filepath.Join(in.setupDir, "skills.json"))
				if err != nil {
					notice = "Claude setup: " + err.Error()
					continue
				}
				in.skills = groups
			}
			sk := newSkillScreen(in.skills)
			if err := in.screen(sk); err != nil {
				return nil, err
			}
			if sk.Back {
				continue
			}
		}
		r := &reviewScreen{selected: chosen, all: in.apps}
		if err := in.screen(r); err != nil {
			return nil, err
		}
		switch r.Action {
		case ActionDry:
			return chosen, nil
		case ActionBack:
			return nil, nil
		}
	}
}

func hasApp(apps []*catalog.App, id string) bool {
	for _, a := range apps {
		if a.ID == id {
			return true
		}
	}
	return false
}

func (in *installer) client() winget.Client { return winget.Client{Path: in.winget, Run: in.run} }

func (in *installer) addRequiredApps(apps []*catalog.App) ([]*catalog.App, error) {
	for _, a := range in.apps {
		a.AddedFor = ""
	}
	var result []*catalog.App
	for _, app := range apps {
		if app.Requires != "" {
			var required *catalog.App
			for _, a := range in.apps {
				if a.ID == app.Requires {
					required = a
					break
				}
			}
			if required != nil && !hasApp(apps, app.Requires) && !hasApp(result, app.Requires) {
				q, err := in.client().List(required.ID)
				if err != nil {
					return nil, err
				}
				switch q.Code {
				case winget.CodeNoInstalled:
					required.AddedFor = app.Name
					in.log.Message(fmt.Sprintf("%s added for %s.", required.Name, app.Name))
					result = append(result, required)
				case winget.CodeOK:
				default:
					return nil, fmt.Errorf("Could not check installed apps (%s). %s", winget.CodeText(q.Code), q.Output)
				}
			}
		}
		result = append(result, app)
	}
	return result, nil
}

// ---- destinations ----

func isDefaultDisk(root string) bool { return strings.EqualFold(root, `C:\`) }

func setDestinations(apps []*catalog.App, disk string) {
	for _, a := range apps {
		a.Location = ""
		if !isDefaultDisk(disk) && a.SupportsCustomLocation {
			a.Location = disk + `Apps\` + a.Name
		}
	}
}

func (in *installer) diskAvailable(root string) bool {
	disks, err := in.env.System.Disks()
	if err != nil {
		return false
	}
	for _, d := range disks {
		if strings.EqualFold(d.Root, root) {
			return true
		}
	}
	return false
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (in *installer) testDestinations(apps []*catalog.App, disk string) error {
	if !in.diskAvailable(disk) {
		return errors.New("The selected disk is no longer available.")
	}
	for _, app := range apps {
		if app.Location == "" {
			continue
		}
		if in.winget != "" {
			installed, err := in.client().List(app.ID)
			if err != nil {
				return err
			}
			if installed.Code == winget.CodeOK {
				continue
			}
			if installed.Code != winget.CodeNoInstalled {
				return fmt.Errorf("Could not check %s: %s", app.Name, installed.Output)
			}
		}
		// Probe only the shared parent; portable installers need to own their exact per-app
		// directory. Never write into existing application folders.
		parent := filepath.Dir(app.Location)
		if exists(app.Location) {
			return errors.New("Destination already exists for a new installation: " + app.Location)
		}
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return err
		}
		probe, err := os.CreateTemp(parent, "*.tmp")
		if err != nil {
			return err
		}
		probe.Close()
		os.Remove(probe.Name())
	}
	return nil
}
