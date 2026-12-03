// baton: switch Claude Code accounts and keep the same chat; hand work to Codex or Copilot; fan out tasks.
// This file only dispatches subcommands; the work lives in internal/*.
package main

import (
	"fmt"
	"io"
	"os"
)

var version = "dev" // set by the release build (-ldflags "-X main.version=...")

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

const usage = `usage: baton [claude flags]            pick an account and a chat, then start (needs a terminal)
       baton find | memory | doctor | notify | fan | install | shell-init | usage | statusline | sessions | handoff | agents | accounts | mcp | version`

func run(args []string, out, errOut io.Writer) int { return runWithStdin(args, os.Stdin, out, errOut) }

func runWithStdin(args []string, in io.Reader, out, errOut io.Writer) int {
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "version":
		fmt.Fprintf(out, "baton %s\n", version)
		return 0
	case "accounts":
		return cmdAccounts(args[1:], out, errOut)
	case "usage":
		return cmdUsage(args[1:], out)
	case "sessions":
		return cmdSessions(args[1:], out)
	case "statusline":
		return cmdStatusline(in, out, errOut)
	case "handoff":
		return cmdHandoff(args[1:], out, errOut)
	case "agents":
		return cmdAgents(args[1:], out, errOut)
	case "shell-init":
		return cmdShellInit(args[1:], out, errOut)
	case "install":
		return cmdInstall(out, errOut)
	case "fan":
		return cmdFan(args[1:], out, errOut)
	case "doctor":
		return cmdDoctor(args[1:], out)
	case "notify":
		return cmdNotify(args[1:], out, errOut)
	case "find":
		return cmdFind(args[1:], out, errOut)
	case "memory":
		return cmdMemory(args[1:], out, errOut)
	case "mcp":
		return cmdMCP(args[1:], out, errOut)
	default: // no subcommand: everything is passed to Claude (baton -c, baton --model opus, ...)
		return cmdLaunch(args, out, errOut)
	}
}
