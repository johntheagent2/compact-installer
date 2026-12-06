// Command export-claude-setup refreshes the claude-setup folder from the maintainer's own
// Claude folder. It is built for maintainers and is not part of the release ZIP.
package main

import (
	"os"

	"github.com/johntheagent2/compact-installer/internal/exportcli"
)

func main() { os.Exit(exportcli.Run(os.Args[1:], os.Stdout, os.Stderr)) }
