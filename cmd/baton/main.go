// baton: switch Claude Code accounts and keep the same chat; hand work to Codex or Copilot; fan out tasks.
// This file only dispatches subcommands; the work lives in internal/*.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/Onethybeing/baton/internal/nocolor"
	"github.com/Onethybeing/baton/internal/shell"
)

var version = "dev" // set by the release build (-ldflags "-X main.version=...")

func main() { os.Exit(run(os.Args[1:], nocolor.Writer(os.Stdout), nocolor.Writer(os.Stderr))) }

const usage = `usage: baton [claude flags]            pick an account and a chat, then start (needs a terminal)
       baton find | note | context | budget | memory | doctor | notify | ps | vscode | fan | install | shell-init | completion | usage | statusline | sessions | handoff | agents | accounts | mcp | version`

// completionUsage is what `baton completion` prints when its shell makes no sense; the command is
// small enough to live here.
const completionUsage = "usage: baton completion powershell|bash|zsh|fish"

// commandUsage is the usage line of every subcommand, by name. `baton <command> --help` (or -h)
// prints it and returns before the command runs, so help never writes: a note, an account, a run.
// Each command prints the same line when its own arguments make no sense.
var commandUsage = map[string]string{
	"accounts":   accountsUsage,
	"agents":     agentsUsage,
	"budget":     budgetUsage,
	"completion": completionUsage,
	"context":    contextUsage,
	"doctor":     doctorUsage,
	"fan":        fanUsage,
	"find":       findUsage,
	"handoff":    handoffUsage,
	"install":    installUsage,
	"mcp":        mcpUsage,
	"memory":     memoryUsage,
	"note":       noteUsage,
	"notify":     notifyUsage,
	"ps":         psUsage,
	"sessions":   sessionsUsage,
	"shell-init": shellInitUsage,
	"statusline": statuslineUsage,
	"usage":      usageUsage,
	"version":    "usage: baton version",
	"vscode":     vscodeUsage,
}

// askedForHelp reports whether args ask a subcommand for its usage.
func askedForHelp(args []string) bool {
	return len(args) > 1 && (args[1] == "-h" || args[1] == "--help")
}

// printJSON writes v as indented JSON (the --json options).
func printJSON(out io.Writer, v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	if _, err := fmt.Fprintln(out, string(b)); err != nil {
		return 1 // e.g. a full disk or a closed pipe: scripts must see the failure
	}
	return 0
}

func run(args []string, out, errOut io.Writer) int { return runWithStdin(args, os.Stdin, out, errOut) }

func runWithStdin(args []string, in io.Reader, out, errOut io.Writer) int {
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	// Before the command runs: a usage line is the whole answer to --help, and no command may act
	// on the flag. `baton note --help` used to save "--help" as a note.
	if line, ok := commandUsage[cmd]; ok && askedForHelp(args) {
		fmt.Fprintln(out, line)
		return 0
	}
	switch cmd {
	case "version":
		fmt.Fprintf(out, "baton %s\n", version)
		return 0
	case "accounts":
		return cmdAccounts(args[1:], out, errOut)
	case "usage":
		return cmdUsage(args[1:], out, errOut)
	case "ps":
		return cmdPs(args[1:], out, errOut)
	case "vscode":
		return cmdVSCode(args[1:], out, errOut)
	case "sessions":
		return cmdSessions(args[1:], out)
	case "statusline":
		return cmdStatusline(in, out, errOut)
	case "handoff":
		return cmdHandoff(args[1:], out, errOut)
	case "agents":
		return cmdAgents(args[1:], out, errOut)
	case "completion": // baton completion powershell|bash|zsh|fish (shell-init already loads it)
		sh := ""
		if len(args) > 1 {
			sh = args[1]
		}
		c, ok := shell.Completion(sh)
		if !ok {
			fmt.Fprintln(errOut, completionUsage)
			return 2
		}
		fmt.Fprint(out, c)
		return 0
	case "shell-init":
		return cmdShellInit(args[1:], out, errOut)
	case "install":
		return cmdInstall(out, errOut)
	case "fan":
		return cmdFan(args[1:], out, errOut)
	case "doctor":
		return cmdDoctor(args[1:], out, errOut)
	case "notify":
		return cmdNotify(args[1:], out, errOut)
	case "find":
		return cmdFind(args[1:], out, errOut)
	case "note":
		return cmdNote(args[1:], out, errOut)
	case "context":
		return cmdContext(args[1:], out, errOut)
	case "budget":
		return cmdBudget(args[1:], out)
	case "memory":
		return cmdMemory(args[1:], out, errOut)
	case "mcp":
		return cmdMCP(args[1:], out, errOut)
	default: // no subcommand: everything is passed to Claude (baton -c, baton --model opus, ...)
		return cmdLaunch(args, out, errOut)
	}
}
