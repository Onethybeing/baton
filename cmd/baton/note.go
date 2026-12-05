package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/ledger"
	"github.com/Onethybeing/baton/internal/paths"
)

const noteUsage = `usage: baton note [decision|todo|gotcha|note] <text>   record a fact for every tool in this project
       baton note done <n>                               close todo #n
       baton context                                     show this project's shared memory`

// noteBy: who is writing: the tool baton started (detected from its home variable) and the account
// whose folder that variable names, or "you" outside any tool.
func noteBy(p paths.Paths) string {
	tool, env := "", ""
	switch {
	case os.Getenv("CLAUDECODE") != "":
		tool, env = "claude", "CLAUDE_CONFIG_DIR"
	case os.Getenv("CODEX_HOME") != "":
		tool, env = "codex", "CODEX_HOME"
	case os.Getenv("COPILOT_HOME") != "":
		tool, env = "copilot", "COPILOT_HOME"
	case os.Getenv("GEMINI_CLI_HOME") != "":
		tool, env = "gemini", "GEMINI_CLI_HOME"
	default:
		return "you"
	}
	home := os.Getenv(env)
	list, _ := accounts.Load(p)
	for _, a := range list {
		if a.Agent != tool {
			continue
		}
		dir := a.Dir
		if dir == "" && tool != "claude" {
			dir = agents.DefaultHome(tool, p.UserHome)
		}
		if tool == "gemini" && dir != "" {
			dir = filepath.Dir(dir) // GEMINI_CLI_HOME holds .gemini
		}
		if accounts.Norm(dir) == accounts.Norm(home) {
			return tool + " (" + a.Name + ")"
		}
	}
	return tool
}

// baton note ...: add to the project's shared memory (see internal/ledger).
func cmdNote(args []string, out, errOut io.Writer) int {
	p, cwd := paths.FromEnv(), "."
	if d, err := os.Getwd(); err == nil {
		cwd = d
	}
	if len(args) == 0 {
		fmt.Fprintln(errOut, noteUsage)
		return 2
	}
	if args[0] == "done" {
		n, err := strconv.Atoi(strings.TrimPrefix(strings.Join(args[1:], ""), "#"))
		if err != nil {
			fmt.Fprintln(errOut, noteUsage)
			return 2
		}
		if _, err := ledger.Done(p, cwd, n, noteBy(p), time.Now()); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintf(out, "Closed todo #%d.\n", n)
		return 0
	}
	kind, text := "note", args
	for _, k := range []string{"decision", "todo", "gotcha", "note"} {
		if args[0] == k {
			kind, text = k, args[1:]
		}
	}
	if len(text) == 0 {
		fmt.Fprintln(errOut, noteUsage)
		return 2
	}
	id, err := ledger.Add(p, cwd, kind, strings.Join(text, " "), noteBy(p), time.Now())
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	fmt.Fprintf(out, "Noted #%d (%s). Every tool sees it in `baton context` and in handoff notes.\n", id, kind)
	return 0
}

// baton context: print the project's shared memory.
func cmdContext(out io.Writer) int {
	cwd, _ := os.Getwd()
	if c := ledger.Render(paths.FromEnv(), cwd); c != "" {
		fmt.Fprint(out, c)
	} else {
		fmt.Fprintln(out, "No shared context yet for this project. Add some: baton note decision <text>")
	}
	return 0
}
