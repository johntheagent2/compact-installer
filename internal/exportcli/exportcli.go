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
		fs.StringVar(&setupDir, name, "claude-setup", "folder to write")
	}
	for _, name := range []string{"SourceProfile", "source-profile"} {
		fs.StringVar(&source, name, profile, "profile path to replace with placeholders")
	}
	if err := fs.Parse(args); err != nil {
		return 2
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
