package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/share"
)

const accountsUsage = `usage: baton accounts list [--json|--table]
       baton accounts add <name> [claude|codex|copilot|gemini|opencode]
       baton accounts rename <old> <new>
       baton accounts remove <name> --yes        (logs it out on this PC; a tool's own folder is kept)
       baton accounts bind <name> <folder> | unbind <folder>
       baton accounts defaults <name> <model|=|-> <effort|=|->     (= keeps, - clears)
       baton accounts separate <name> on|off     (on: shares no chats, skills, settings or MCP servers)`

// tableCell keeps control characters from introducing rows, columns or
// terminal escapes. Ordinary path separators stay readable.
func tableCell(value string) string {
	var cell strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) {
			quoted := strconv.QuoteRune(r)
			cell.WriteString(quoted[1 : len(quoted)-1])
		} else {
			cell.WriteRune(r)
		}
	}
	return cell.String()
}

// baton accounts ...: the account list for scripts and agents (the menus do the same things).
// list: one line per account, fields split by \x1f: name dir model effort email folders('|') agent.
func cmdAccounts(args []string, out, errOut io.Writer) int {
	p := paths.FromEnv()
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	fail := func(err error) int {
		fmt.Fprintln(errOut, err)
		return 1
	}
	switch arg(0) {
	case "list":
		list, err := accounts.Load(p)
		if err != nil {
			return fail(err)
		}
		if arg(1) == "--table" {
			table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(table, "Name\tTool\tEmail\tFolders")
			for _, a := range list {
				email := accounts.Email(p, a)
				if email == "" || email == a.Agent {
					email = "-"
				}
				folders := strings.Join(a.Folders, ", ")
				if folders == "" {
					folders = "-"
				}
				fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", tableCell(a.Name), tableCell(a.Agent), tableCell(email), tableCell(folders))
			}
			if err := table.Flush(); err != nil {
				return fail(err)
			}
			return 0
		}
		if arg(1) == "--json" {
			rows := []map[string]any{}
			for _, a := range list {
				folders := a.Folders
				if folders == nil {
					folders = []string{}
				}
				rows = append(rows, map[string]any{"name": a.Name, "dir": a.Dir, "model": a.Model, "effort": a.Effort,
					"email": accounts.Email(p, a), "folders": folders, "agent": a.Agent, "separate": a.Separate})
			}
			return printJSON(out, rows)
		}
		for _, a := range list {
			fmt.Fprintln(out, strings.Join([]string{a.Name, a.Dir, a.Model, a.Effort, accounts.Email(p, a), strings.Join(a.Folders, "|"), a.Agent}, "\x1f"))
		}
		return 0
	case "add":
		acc, err := accounts.Add(p, arg(1), arg(2))
		if err != nil {
			return fail(err)
		}
		if acc.Agent == "claude" {
			if _, err := share.Sync(p, acc.Dir); err != nil {
				return fail(err)
			}
		}
		fmt.Fprintln(out, acc.Dir)
		return 0
	case "rename":
		if err := accounts.Rename(p, arg(1), arg(2)); err != nil {
			return fail(err)
		}
		name := accounts.SafeName(arg(2))
		if old := claude.SnapshotFile(p, arg(1)); fileExists(old) {
			os.Rename(old, claude.SnapshotFile(p, name))
		}
		if accounts.ReadLast(p) == arg(1) {
			accounts.WriteLast(p, name)
		}
		return 0
	case "remove":
		if arg(2) != "--yes" {
			fmt.Fprintf(errOut, "This logs '%s' out on this PC and deletes its folder (a tool's own folder and the shared history are kept). Add --yes to confirm.\n", arg(1))
			return 2
		}
		kept, toDelete, err := accounts.Remove(p, arg(1))
		if err != nil {
			return fail(err)
		}
		if kept != "" {
			fmt.Fprintf(out, "Kept %s: it is the tool's own folder.\n", kept)
		} else if err := share.RemoveAccountDir(p, toDelete); err != nil {
			return fail(err)
		}
		os.Remove(claude.SnapshotFile(p, arg(1)))
		return 0
	case "bind":
		if err := accounts.Bind(p, arg(1), arg(2)); err != nil {
			return fail(err)
		}
		return 0
	case "separate":
		on := arg(2) == "on"
		if !on && arg(2) != "off" {
			fmt.Fprintln(errOut, accountsUsage)
			return 2
		}
		if on { // unlink first: if that fails, the account is not marked separate and the next start links again
			list, err := accounts.Load(p)
			if err != nil {
				return fail(err)
			}
			found := false
			for _, a := range list {
				if a.Name == arg(1) && a.Agent == "claude" {
					found = true
					if err := share.Unlink(p, a.Dir); err != nil {
						return fail(err)
					}
				}
			}
			if !found {
				return fail(fmt.Errorf("no Claude account named %q", arg(1)))
			}
		}
		if err := accounts.SetSeparate(p, arg(1), on); err != nil {
			return fail(err)
		}
		if !on {
			fmt.Fprintf(out, "%s shares again from its next start (folders that now have their own files stay as they are).\n", arg(1))
			return 0
		}
		fmt.Fprintf(out, "%s is now separate: it keeps its own chats, skills, settings and MCP servers.\nChats made before stay in the shared history of the other accounts.\n", arg(1))
		return 0
	case "unbind":
		removed, err := accounts.Unbind(p, arg(1))
		if err != nil {
			return fail(err)
		}
		for _, r := range removed {
			fmt.Fprintln(out, r)
		}
		return 0
	case "defaults":
		if err := accounts.SetDefaults(p, arg(1), arg(2), arg(3)); err != nil {
			return fail(err)
		}
		return 0
	}
	fmt.Fprintln(errOut, accountsUsage)
	return 2
}

func fileExists(f string) bool { _, err := os.Stat(f); return err == nil }
