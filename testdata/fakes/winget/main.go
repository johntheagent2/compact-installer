// Fake winget used by tests. Behavior is chosen with COMPACT_TEST_SCENARIO and every call is
// appended to the file named by COMPACT_TEST_CALLS.
package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	args := os.Args[1:]
	scenario := os.Getenv("COMPACT_TEST_SCENARIO")
	calls := os.Getenv("COMPACT_TEST_CALLS")
	if calls != "" {
		f, _ := os.OpenFile(calls, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		fmt.Fprintln(f, strings.Join(args, " "))
		f.Close()
	}
	exit := func(code uint32) { os.Exit(int(int32(code))) }
	if len(args) == 0 {
		exit(87)
	}
	switch scenario {
	case "ansi-utf8":
		fmt.Print("\x1b[32mGreen éè Việt\x1b[0m\r\n")
		fmt.Fprint(os.Stderr, "\x1b[31mred err\x1b[0m\n")
		exit(0x8A150008)
	case "env":
		fmt.Printf("DO_NOT_TRACK=%s EXTRA=%s\n", os.Getenv("DO_NOT_TRACK"), os.Getenv("EXTRA"))
		exit(0)
	}
	if args[0] == "--version" {
		fmt.Println("v1.29.380")
		exit(0)
	}
	id := ""
	for i, a := range args {
		if a == "--id" && i+1 < len(args) {
			id = args[i+1]
		}
	}
	countInstalls := func() int {
		data, _ := os.ReadFile(calls)
		n := 0
		for _, l := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(l, "install --id "+id+" ") {
				n++
			}
		}
		return n
	}
	switch args[0] {
	case "show":
		if scenario == "missing-package" {
			fmt.Fprintln(os.Stderr, "Package unavailable")
			exit(0x8A150014)
		}
		fmt.Println("Verified package installer")
		exit(0)
	case "list":
		if scenario == "list-error" {
			fmt.Fprintln(os.Stderr, "Cannot open package source.")
			exit(0x8A150045)
		}
		if scenario == "node-installed" && id == "OpenJS.NodeJS.LTS" {
			fmt.Println("Already installed")
			exit(0)
		}
		if scenario == "mixed" && id == "Valve.Steam" {
			fmt.Println("Application deja installee")
			exit(0)
		}
		fmt.Println("No installed package matches.")
		exit(0x8A150014)
	}
	has := func(s string) bool {
		for _, a := range args {
			if a == s {
				return true
			}
		}
		return false
	}
	if !has("--no-upgrade") || !has("--silent") || !has("--exact") {
		fmt.Fprintln(os.Stderr, "Missing safe installation flags.")
		exit(87)
	}
	fail := func() {
		fmt.Fprintln(os.Stderr, "Download failed: connection lost.")
		exit(0x8A150008)
	}
	switch {
	case (scenario == "claude-fail" || scenario == "claude-retry") && id == "Anthropic.ClaudeCode":
		if scenario == "claude-fail" || countInstalls() == 1 {
			fail()
		}
	case scenario == "node-retry" && id == "OpenJS.NodeJS.LTS":
		if countInstalls() == 1 {
			fail()
		}
	case (scenario == "mixed" || scenario == "retry") && id == "Discord.Discord":
		if scenario == "mixed" || countInstalls() == 1 {
			fail()
		}
	case scenario == "already":
		exit(0x8A150061)
	case scenario == "reboot":
		exit(0x8A150109)
	case scenario == "unknown-exit":
		fmt.Fprintln(os.Stderr, "Unexpected installer error.")
		exit(87)
	}
	fmt.Println("Installation completed.")
	exit(0)
}
