// Package exportcli is the entry point of the Claude setup export program.
package exportcli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/johntheagent2/compact-installer/internal/claudesetup"
)

// Run executes the export with command-line args and returns the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	profile := os.Getenv("USERPROFILE")
	fs := flag.NewFlagSet("export-claude-setup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var claudeDir, lock, setupDir, source string
	for _, name := range []string{"SourceClaudeDir", "source-claude-dir"} {
		fs.StringVar(&claudeDir, name, filepath.Join(profile, ".claude"), "Claude folder to read")
	}
	for _, name := range []string{"SkillLockPath", "skill-lock-path"} {
		fs.StringVar(&lock, name, filepath.Join(profile, ".agents", ".skill-lock.json"), "skills lock file")
	}
	for _, name := range []string{"SetupDir", "setup-dir"} {
		fs.StringVar(&setupDir, name, "", "folder to write (default: claude-setup beside the nearest go.mod)")
	}
	for _, name := range []string{"SourceProfile", "source-profile"} {
		fs.StringVar(&source, name, profile, "profile path to replace with placeholders")
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if setupDir == "" {
		dir, err := defaultSetupDir()
		if err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		setupDir = dir
	}
	written, err := claudesetup.Export(claudesetup.ExportOptions{
		SourceClaudeDir: claudeDir, SkillLockPath: lock, SetupDir: setupDir, SourceProfile: source,
	})
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return 1
	}
	fmt.Fprintf(stdout, "Exported %d files to %s:\n", len(written), setupDir)
	for _, w := range written {
		fmt.Fprintln(stdout, "  "+w)
	}
	fmt.Fprintln(stdout, "Review with: git diff -- claude-setup")
	return 0
}

// defaultSetupDir is the claude-setup folder in the nearest ancestor of the working directory
// that holds a go.mod, so the export lands in the repository wherever it is run from.
func defaultSetupDir() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for dir := wd; ; {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, "claude-setup"), nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("No go.mod found in %s or any parent folder, so the default claude-setup folder is unknown. Run from inside the repository or pass -SetupDir.", wd)
		}
		dir = parent
	}
}
