// Fake claude/npx used by tests. It is built twice, as claude.exe and npx.exe. It records its
// command line and telemetry variables. COMPACT_TEST_FAIL makes any call containing that text fail.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	tool := strings.TrimSuffix(filepath.Base(os.Args[0]), filepath.Ext(os.Args[0]))
	line := tool + " " + strings.Join(os.Args[1:], " ")
	if calls := os.Getenv("COMPACT_TEST_CALLS"); calls != "" {
		f, _ := os.OpenFile(calls, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		fmt.Fprintf(f, "%s | DO_NOT_TRACK=%s DISABLE_TELEMETRY=%s\n", line, os.Getenv("DO_NOT_TRACK"), os.Getenv("DISABLE_TELEMETRY"))
		f.Close()
	}
	if fail := os.Getenv("COMPACT_TEST_FAIL"); fail != "" && strings.Contains(line, fail) {
		fmt.Fprintln(os.Stderr, "Simulated failure: network unreachable.")
		os.Exit(1)
	}
	fmt.Println("ok")
}
