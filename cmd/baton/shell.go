package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/shell"
)

// baton shell-init powershell|bash|zsh: shell code for the profile line (PATH, cc, claude-<name>).
func cmdShellInit(args []string, out, errOut io.Writer) int {
	if len(args) != 1 || (args[0] != "powershell" && args[0] != "bash" && args[0] != "zsh") {
		fmt.Fprintln(errOut, "usage: baton shell-init powershell|bash|zsh")
		return 2
	}
	exe, _ := os.Executable()
	fmt.Fprint(out, shell.ShellInit(paths.FromEnv(), args[0], exe))
	return 0
}

// baton install: profile line, status line, slash commands. Safe to run again.
func cmdInstall(out, errOut io.Writer) int {
	p := paths.FromEnv()
	notes, err := shell.Install(p, shell.DefaultOptions(p))
	for _, n := range notes {
		fmt.Fprintln(out, n)
	}
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	fmt.Fprintln(out, "\nDone. Open a new terminal and run: baton")
	return 0
}
