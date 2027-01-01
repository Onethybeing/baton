package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/Onethybeing/baton/internal/memory"
)

// projectRoot: the git repository root of the current folder, else the folder itself.
func projectRoot() string {
	cwd, _ := os.Getwd()
	if out, err := exec.Command("git", "-C", cwd, "rev-parse", "--show-toplevel").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return cwd
}

// memoryUsage is the usage line `baton memory --help` prints.
const memoryUsage = "usage: baton memory [sync [--from <file>] [--write]]"

// baton memory [sync [--from <file>] [--write]]: keep CLAUDE.md, AGENTS.md, GEMINI.md and
// .github/copilot-instructions.md in step.
func cmdMemory(args []string, out, errOut io.Writer) int {
	dir := projectRoot()
	if len(args) == 0 {
		fmt.Fprintf(out, "Agent instruction files in %s:\n", dir)
		for _, f := range memory.Status(dir) {
			state := "missing"
			switch {
			case f.Exists && f.Newest:
				state = fmt.Sprintf("%d bytes, newest", f.Size)
			case f.Exists && f.Same:
				state = fmt.Sprintf("%d bytes, same as newest", f.Size)
			case f.Exists:
				state = fmt.Sprintf("%d bytes, differs from newest", f.Size)
			}
			fmt.Fprintf(out, "  %-36s %s\n", f.Name, state)
		}
		fmt.Fprintln(out, "Copy one to the others: baton memory sync [--from <file>] [--write]")
		return 0
	}
	if args[0] != "sync" {
		fmt.Fprintln(errOut, memoryUsage)
		return 2
	}
	from, write := "", false
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--write":
			write = true
		case "--from":
			if i+1 < len(args) {
				from = args[i+1]
				i++
			}
		}
	}
	plan, err := memory.Sync(dir, from, write)
	for _, l := range plan {
		fmt.Fprintln(out, l)
	}
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	return 0
}
