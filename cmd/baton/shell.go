package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Onethybeing/baton/internal/doctor"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/shell"
)

// shellInitUsage is the usage line `baton shell-init --help` prints.
const shellInitUsage = "usage: baton shell-init powershell|bash|zsh|fish"

// baton shell-init powershell|bash|zsh|fish: shell code for the profile line (PATH, cc, claude-<name>).
func cmdShellInit(args []string, out, errOut io.Writer) int {
	if len(args) != 1 || (args[0] != "powershell" && args[0] != "bash" && args[0] != "zsh" && args[0] != "fish") {
		fmt.Fprintln(errOut, shellInitUsage)
		return 2
	}
	exe, _ := os.Executable()
	fmt.Fprint(out, shell.ShellInit(paths.FromEnv(), args[0], exe))
	return 0
}

// installUsage is the usage line `baton install --help` prints.
const installUsage = "usage: baton install"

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

// doctorUsage is the usage line `baton doctor --help` prints.
const doctorUsage = "usage: baton doctor [--fix] [--json]"

// baton doctor [--fix] [--json]: check the install and optionally repair it.
func cmdDoctor(args []string, out, errOut io.Writer) int {
	var fix, asJSON bool
	for _, arg := range args {
		switch arg {
		case "--json":
			asJSON = true
		case "--fix":
			fix = true
		default:
			fmt.Fprintln(errOut, doctorUsage)
			return 2
		}
	}
	p := paths.FromEnv()
	o := shell.DefaultOptions(p)
	checks := doctor.Run(p, o)
	if fix && doctor.NeedsInstall(checks) {
		log := out
		if asJSON {
			log = errOut
		}
		notes, err := shell.Install(p, o)
		for _, n := range notes {
			fmt.Fprintln(log, n)
		}
		if err != nil {
			fmt.Fprintln(log, err)
		}
		fmt.Fprintln(log)
		checks = doctor.Run(p, o)
	}
	if asJSON {
		if code := printJSON(out, doctor.JSONRows(checks)); code != 0 {
			return code
		}
	} else {
		doctor.Print(out, checks)
	}
	if doctor.Failed(checks) {
		return 1
	}
	return 0
}
