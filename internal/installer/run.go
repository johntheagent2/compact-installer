package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/johntheagent2/compact-installer/internal/catalog"
	"github.com/johntheagent2/compact-installer/internal/claudesetup"
	"github.com/johntheagent2/compact-installer/internal/runlog"
	"github.com/johntheagent2/compact-installer/internal/ui"
	"github.com/johntheagent2/compact-installer/internal/winget"
)

const claudeCodeID = "Anthropic.ClaudeCode"

type installer struct {
	env       Env
	th        *ui.Theme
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
	th := ui.New(env.Terminal.Renderer())
	code := runInstaller(env, th)
	if env.System.OwnsConsole() && env.System.Interactive() {
		fmt.Fprintln(env.Out)
		_, _ = env.Terminal.RunScreen(&keyScreen{text: th.Hint("press any key to exit")})
	}
	return code
}

func runInstaller(env Env, th *ui.Theme) int {
	log, err := runlog.New(env.ExeDir, env.Now, env.Out)
	if err != nil {
		fmt.Fprintln(env.Out, th.Line(ui.Failed, "failed", th.Red("No log could be created. Extract the installer into a folder you can write to.")))
		return 1
	}
	defer log.Close()
	in := &installer{
		env: env, th: th, log: log,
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
		in.print(th.Line(ui.Failed, "failed", th.Red(msg)), in.logPath())
		return 1
	}
	return code
}

func (in *installer) screen(m tea.Model) error {
	_, err := in.env.Terminal.RunScreen(m)
	return err
}

// step runs work under a live area; the area is gone when the work ends.
func (in *installer) step(live Live, work func()) error {
	return in.env.Terminal.RunStep(live, work)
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
	in.print(in.th.Header(in.env.Version), "")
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
		in.winget = winget.Find(in.env.System.WinGetCandidates(), in.run, in.log.LogOnly)
		if in.winget == "" {
			in.log.LogOnly("Prerequisite missing: working WinGet 1.9 or newer is required.")
			th := in.th
			in.print(th.Line(ui.Needs, "winget", th.Yellow("WinGet 1.9 or newer was not found")), "",
				ui.Body("The installer can register Microsoft App Installer,"),
				ui.Body("then repair WinGet for your account only."), "")
			key, err := in.keyPrompt(th.Prompt(ui.KeyHint{Key: "p", Text: "prepare WinGet and retry"}, ui.KeyHint{Text: "any other key change selection"}))
			if err != nil {
				return 0, err
			}
			if key != "p" {
				selection = nil
				continue
			}
			var version string
			var prepErr error
			err = in.step(Live{Tag: "winget", Label: "Preparing WinGet", Detail: "this can take a few minutes"}, func() {
				in.winget, version, prepErr = winget.Prepare(in.env.System.WinGetCandidates, in.run, in.log.LogOnly)
			})
			if err != nil {
				return 0, err
			}
			if prepErr != nil {
				return 0, prepErr
			}
			in.print(th.Line(ui.Done, "winget", th.Green(ui.SymDone)+" WinGet "+version+" ready"))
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
			if _, err := in.keyPrompt("\n" + in.th.Prompt(ui.KeyHint{Text: "any key change selection"})); err != nil {
				return 0, err
			}
			selection = nil
			continue
		}
		key, err := in.keyPrompt("\n" + in.th.Prompt(ui.KeyHint{Key: "i", Text: "install"}, ui.KeyHint{Key: "c", Text: "change selection"}, ui.KeyHint{Text: "any other key exit"}))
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
		in.log.LogOnly("Cancelled. No installations were requested.")
		in.log.LogOnly("Log: " + in.log.Path)
		in.print("", ui.Body(in.th.Grey("No installations were requested.")), in.logPath())
		return 0, nil
	}
	var names []string
	for _, a := range selection {
		names = append(names, a.Name)
	}
	in.log.LogOnly("Selected apps: " + strings.Join(names, ", "))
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
	s := newDiskScreen(in.frame(), disks, notice)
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
		s := &appScreen{frame: in.frame(), apps: in.apps, notice: notice, pos: pos}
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
			sk := newSkillScreen(in.frame(), in.skills)
			if err := in.screen(sk); err != nil {
				return nil, err
			}
			if sk.Back {
				continue
			}
		}
		r := &reviewScreen{frame: in.frame(), selected: chosen, all: in.apps}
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
					in.log.LogOnly(fmt.Sprintf("%s added for %s.", required.Name, app.Name))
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
