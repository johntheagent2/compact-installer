package installer

import (
	"fmt"
	"strings"

	"github.com/johntheagent2/compact-installer/internal/runlog"
	"github.com/johntheagent2/compact-installer/internal/runner"
)

// loggedRunner writes every command, its output and its exit code to the run log.
type loggedRunner struct {
	inner runner.Runner
	log   *runlog.Log
}

func (r loggedRunner) Run(name string, args []string, extraEnv []string) runner.Result {
	r.log.LogOnly(name + " " + strings.Join(args, " "))
	res := r.inner.Run(name, args, extraEnv)
	if res.Err != nil {
		r.log.LogOnly("Could not run: " + res.Err.Error())
	} else if res.Output != "" {
		for _, line := range strings.Split(res.Output, "\n") {
			r.log.LogOnly(line)
		}
	}
	r.log.LogOnly(fmt.Sprintf("Exit code: 0x%08X", uint32(res.ExitCode)))
	return res
}
