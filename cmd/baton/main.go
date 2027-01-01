// baton: switch Claude Code accounts and keep the same chat; hand work to Codex or Copilot; fan out tasks.
// This file only dispatches subcommands; the work lives in internal/*.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/Onethybeing/baton/internal/nocolor"
	"github.com/Onethybeing/baton/internal/shell"
)

var version = "dev" // set by the release build (-ldflags "-X main.version=...")

func main() { os.Exit(run(os.Args[1:], nocolor.Writer(os.Stdout), nocolor.Writer(os.Stderr))) }

const usage = `usage: baton [claude flags]            pick an account and a chat, then start (needs a terminal)
       baton find | export | note | context | budget | memory | doctor | notify | ps | vscode | fan | install | shell-init | completion | usage | statusline | sessions | handoff | agents | accounts | mcp | version`

var subcommandUsage = map[string]string{
	"accounts":   accountsUsage,
	"agents":     "usage: baton agents installed [--fresh]",
	"budget":     "usage: baton budget [--hook]",
	"completion": "usage: baton completion powershell|bash|zsh|fish",
	"context":    "usage: baton context [--hook|--json]",
	"doctor":     "usage: baton doctor [--fix] [--json]",
	"export":     exportUsage,
	"fan":        fanUsage,
	"find":       "usage: baton find <text> [--json]   (searches chat titles and your requests in Claude, Codex, Copilot, Gemini and OpenCode)",
	"handoff": `usage: baton handoff [folder [from-agent [from-account [chat-id [account-folder]]]]]
       baton handoff --export [file] | --import <file>`,
	"install":    "usage: baton install",
	"mcp":        "usage: baton mcp [--list | --remove <name>]",
	"memory":     "usage: baton memory [sync [--from <file>] [--write]]",
	"note":       noteUsage,
	"notify":     "usage: baton notify [on|off|test]",
	"ps":         "usage: baton ps [--json]",
	"sessions":   "usage: baton sessions [folder [limit [sinceMs]]] [--tsv]",
	"shell-init": "usage: baton shell-init powershell|bash|zsh|fish",
	"statusline": "usage: baton statusline",
	"usage":      "usage: baton usage [--json|--history]",
	"version":    "usage: baton version [--json]",
	"vscode":     "usage: baton vscode [<account>|off]",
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
	// Only the first argument is special. Later words can be note or search text.
	if len(args) > 1 && (args[1] == "--help" || args[1] == "-h") {
		if text, ok := subcommandUsage[cmd]; ok {
			fmt.Fprintln(out, text)
			return 0
		}
	}
	switch cmd {
	case "version":
		if len(args) > 1 && args[1] == "--json" {
			return printJSON(out, map[string]string{
				"version": version,
				"go":      runtime.Version(),
				"os":      runtime.GOOS,
				"arch":    runtime.GOARCH,
			})
		}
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
			fmt.Fprintln(errOut, subcommandUsage[cmd])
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
		if len(args) > 1 && args[1] == "--hook" {
			notifyHook(in)
			return 0 // a hook must never fail or slow Claude
		}
		return cmdNotify(args[1:], out, errOut)
	case "find":
		return cmdFind(args[1:], out, errOut)
	case "export":
		return cmdExport(args[1:], out, errOut)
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
