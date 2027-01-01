package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/paths"
)

// '-' means empty (kept from the old helpers: Windows PowerShell 5.1 drops empty arguments).
func undash(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

// handoffUsage is the usage line `baton handoff --help` prints.
const handoffUsage = "usage: baton handoff [<folder>] [<agent>] [<account>] [<chat>] [<home>]   (or --export [<file>] | --import <file>)"

// baton handoff <folder> <from agent> <from account> [claude chat id] [from account folder]
func cmdHandoff(args []string, out, errOut io.Writer) int {
	if len(args) > 0 && (args[0] == "--export" || args[0] == "--import") {
		return cmdBundle(args, out, errOut)
	}
	a := make([]string, 5)
	for i := range a {
		if i < len(args) {
			a[i] = undash(args[i])
		}
	}
	if a[0] == "" {
		a[0] = "."
	}
	if a[1] == "" {
		a[1] = "claude"
	}
	prompt, err := agents.Handoff(paths.FromEnv(), a[0], a[1], a[2], a[3], a[4])
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	fmt.Fprintln(out, prompt)
	return 0
}

// agentsUsage is the usage line `baton agents --help` prints.
const agentsUsage = "usage: baton agents installed [--fresh]"

// baton agents installed [--fresh]: agents on PATH, one per line ("claude" first).
func cmdAgents(args []string, out, errOut io.Writer) int {
	if len(args) == 0 || args[0] != "installed" {
		fmt.Fprintln(errOut, agentsUsage)
		return 2
	}
	fresh := len(args) > 1 && args[1] == "--fresh"
	fmt.Fprintln(out, strings.Join(agents.Installed(paths.FromEnv(), fresh), "\n"))
	return 0
}
