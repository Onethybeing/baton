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
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/ledger"
	"github.com/Onethybeing/baton/internal/paths"
)

const noteUsage = `usage: baton note [decision|todo|gotcha|note] <text>   record a fact for every tool in this project
       baton note done <n>                               close todo #n
       baton note drop <n>                               hide entry #n from shared context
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
	if name := accountFor(p, tool, os.Getenv(env)); name != "" {
		return tool + " (" + name + ")"
	}
	return tool
}

// accountFor: the baton account of tool whose folder home (the tool's home variable) names; "" if
// none. An empty home is the tool's default folder (Claude: the main account).
func accountFor(p paths.Paths, tool, home string) string {
	if home == "" && tool == "claude" {
		home = p.ClaudeMain // no CLAUDE_CONFIG_DIR: the main folder
	}
	list, _ := accounts.Load(p)
	for _, a := range list {
		if a.Agent != tool {
			continue
		}
		dir := a.Dir
		switch {
		case dir == "" && tool == "claude":
			dir = p.ClaudeMain // compare real folders, so an explicit CLAUDE_CONFIG_DIR=~/.claude matches too
		case dir == "":
			dir = agents.DefaultHome(tool, p.UserHome)
		}
		if tool == "gemini" && dir != "" {
			dir = filepath.Dir(dir) // GEMINI_CLI_HOME holds .gemini
		}
		if accounts.Norm(dir) == accounts.Norm(home) {
			return a.Name
		}
	}
	return ""
}

// baton budget [--hook]: this Claude account's usage, so Claude can plan to finish cleanly. --hook is
// the per-prompt reminder `baton install` registers: silent below 50%, never fails the prompt.
func cmdBudget(args []string, out io.Writer) int {
	p := paths.FromEnv()
	hook := len(args) > 0 && args[0] == "--hook"
	name := accountFor(p, "claude", os.Getenv("CLAUDE_CONFIG_DIR"))
	if name == "" {
		if !hook {
			fmt.Fprintln(out, "This Claude folder is not a baton account (see baton accounts list).")
		}
		return 0
	}
	s, ok := claude.ReadSnapshot(p, name)
	fmt.Fprint(out, claude.BudgetWithHistory(name, s, claude.ReadHistory(p, name), ok, time.Now(), hook))
	return 0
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
	if args[0] == "drop" {
		if len(args) != 2 {
			fmt.Fprintln(errOut, noteUsage)
			return 2
		}
		n, err := strconv.Atoi(strings.TrimPrefix(args[1], "#"))
		if err != nil {
			fmt.Fprintln(errOut, noteUsage)
			return 2
		}
		if _, err := ledger.Drop(p, cwd, n, noteBy(p), time.Now()); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintf(out, "Dropped entry #%d.\n", n)
		return 0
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

// baton context [--hook|--json]: print the project's shared memory (--json: every live entry, by section). --hook is the session-start hook
// `baton install` registers: it prints nothing for a project without notes, so no tokens are spent.
func cmdContext(args []string, out, errOut io.Writer) int {
	cwd, _ := os.Getwd()
	if len(args) > 0 && args[0] == "--json" {
		c, err := ledger.Sections(paths.FromEnv(), cwd)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		return printJSON(out, c)
	}
	c := ledger.Render(paths.FromEnv(), cwd)
	switch {
	case len(args) > 0 && args[0] == "--hook":
		if c != "" {
			// Claude Code cuts hook output over 10,000 characters to a preview: stay under it, whole lines only
			if len(c) > 9000 {
				c = c[:strings.LastIndex(c[:9000], "\n")+1] + "(More in `baton context`.)\n"
			}
			fmt.Fprintf(out, "[baton] Shared project memory for %s (from `baton note` and earlier handoffs; add to it with `baton note`):\n\n%s", filepath.Base(ledger.Root(cwd)), c)
		}
	case c != "":
		fmt.Fprint(out, c)
	default:
		fmt.Fprintln(out, "No shared context yet for this project. Add some: baton note decision <text>")
	}
	return 0
}
