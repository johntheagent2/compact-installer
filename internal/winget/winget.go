// Package winget finds, prepares and drives WinGet through the command runner.
package winget

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/johntheagent2/compact-installer/internal/runner"
)

// WinGet exit codes, compared as unsigned 32-bit HRESULTs.
const (
	CodeOK               uint32 = 0x00000000
	CodeNoInstalled      uint32 = 0x8A150014
	CodeRestartRequired  uint32 = 0x8A150109
	CodeAlreadyInstalled uint32 = 0x8A150061
	CodeInstallerSaysHas uint32 = 0x8A15010D
)

// Out is a WinGet result with the unsigned exit code.
type Out struct {
	Code   uint32
	Output string
}

// CodeText formats a code as 0x%08X.
func CodeText(code uint32) string { return fmt.Sprintf("0x%08X", code) }

// Client drives one winget.exe.
type Client struct {
	Path string
	Run  runner.Runner
}

// Exec runs winget with args.
func (c Client) Exec(args ...string) (Out, error) {
	res := c.Run.Run(c.Path, args, nil)
	if res.Err != nil {
		return Out{}, fmt.Errorf("WinGet did not return an exit code.")
	}
	return Out{Code: uint32(res.ExitCode), Output: res.Output}, nil
}

var common = []string{"--source", "winget", "--accept-source-agreements", "--disable-interactivity"}

// List asks whether a package id is installed.
func (c Client) List(id string) (Out, error) {
	return c.Exec(append([]string{"list", "--id", id, "--exact"}, common...)...)
}

// UnexpectedCodeError is returned by IsInstalled when List exits with a code that means neither
// "installed" nor "not installed".
type UnexpectedCodeError struct{ Out Out }

func (e *UnexpectedCodeError) Error() string {
	return fmt.Sprintf("Could not check installed apps (%s). %s", CodeText(e.Out.Code), e.Out.Output)
}

// IsInstalled reports whether a package id is installed. Any exit code other than installed or
// not-installed is an *UnexpectedCodeError.
func (c Client) IsInstalled(id string) (bool, error) {
	out, err := c.List(id)
	if err != nil {
		return false, err
	}
	switch out.Code {
	case CodeOK:
		return true, nil
	case CodeNoInstalled:
		return false, nil
	}
	return false, &UnexpectedCodeError{Out: out}
}

// Show checks a package (and optional version and architecture).
func (c Client) Show(id, version, arch string) (Out, error) {
	args := append([]string{"show", "--id", id, "--exact"}, common...)
	if version != "" {
		args = append(args, "--version", version)
	}
	if arch != "" {
		args = append(args, "--architecture", arch)
	}
	return c.Exec(args...)
}

// InstallArgs are the arguments of the install command.
func InstallArgs(id, version, arch, location string) []string {
	args := []string{"install", "--id", id, "--exact", "--source", "winget", "--silent", "--no-upgrade", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity"}
	if version != "" {
		args = append(args, "--version", version)
	}
	if arch != "" {
		args = append(args, "--architecture", arch)
	}
	if location != "" {
		args = append(args, "--location", location)
	}
	return args
}

// Install runs the install command.
func (c Client) Install(id, version, arch, location string) (Out, error) {
	return c.Exec(InstallArgs(id, version, arch, location)...)
}

var versionRe = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

func atLeast19(output string) bool {
	m := versionRe.FindStringSubmatch(output)
	if m == nil {
		return false
	}
	n := [3]int{}
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	if n[0] != 1 {
		return n[0] > 1
	}
	return n[1] >= 9
}

// Find returns the first candidate that is a working WinGet 1.9 or newer, or "".
func Find(candidates []string, run runner.Runner, log func(string)) string {
	p, _ := FindVersion(candidates, run, log)
	return p
}

// FindVersion is Find that also returns the WinGet version, for example "1.12.350".
func FindVersion(candidates []string, run runner.Runner, log func(string)) (path, version string) {
	seen := map[string]bool{}
	for _, cand := range candidates {
		key := strings.ToLower(cand)
		if cand == "" || seen[key] {
			continue
		}
		seen[key] = true
		out, err := Client{Path: cand, Run: run}.Exec("--version")
		if err != nil {
			log("WinGet check failed: " + err.Error())
			continue
		}
		if out.Code == CodeOK && atLeast19(out.Output) {
			return cand, strings.TrimPrefix(versionRe.FindString(out.Output), "v")
		}
	}
	return "", ""
}

const recoveryLink = "https://apps.microsoft.com/detail/9nblggh4nns1"

const registerScript = `Add-AppxPackage -RegisterByFamilyName -MainPackage Microsoft.DesktopAppInstaller_8wekyb3d8bbwe -ErrorAction Stop`

// Microsoft's documented repair route, current user only.
const repairScript = `$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
Install-PackageProvider -Name NuGet -MinimumVersion 2.8.5.201 -Scope CurrentUser -Force | Out-Null
Install-Module -Name Microsoft.WinGet.Client -Repository PSGallery -Scope CurrentUser -Force -AllowClobber
Import-Module Microsoft.WinGet.Client
Repair-WinGetPackageManager -Latest -Force | Out-Null`

func powershell(run runner.Runner, script string) runner.Result {
	return run.Run("powershell.exe", []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script}, nil)
}

// Prepare registers App Installer, then repairs WinGet, and returns a working winget path and
// its version. candidates is called again after each step because new copies may have appeared.
func Prepare(candidates func() []string, run runner.Runner, log func(string)) (string, string, error) {
	if p, v := FindVersion(candidates(), run, log); p != "" {
		return p, v, nil
	}
	log("Preparing WinGet...")
	if res := powershell(run, registerScript); res.ExitCode != 0 || res.Err != nil {
		log("App Installer registration: " + res.Output)
	}
	if p, v := FindVersion(candidates(), run, log); p != "" {
		return p, v, nil
	}
	log("Installing the Microsoft.WinGet.Client prerequisite from PowerShell Gallery...")
	if res := powershell(run, repairScript); res.ExitCode != 0 || res.Err != nil {
		return "", "", fmt.Errorf("Automatic WinGet setup failed: %s Install or update Microsoft App Installer, then run compact-installer.exe again. %s", res.Output, recoveryLink)
	}
	p, v := FindVersion(candidates(), run, log)
	if p == "" {
		return "", "", fmt.Errorf("WinGet is still unavailable after setup. Sign out and back in, then run compact-installer.exe again. If it still fails, install or update Microsoft App Installer.")
	}
	return p, v, nil
}
