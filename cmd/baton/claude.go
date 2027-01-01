package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/paths"
)

// usageUsage is the usage line `baton usage --help` prints.
const usageUsage = "usage: baton usage [--history | --json]"

// baton usage: usage of every Claude account (the /usage-all command).
// baton usage --history: daily peaks of the last 7 days per account.
func cmdUsage(args []string, out, errOut io.Writer) int {
	if len(args) > 0 && args[0] == "--json" {
		rows, err := claude.UsageList(paths.FromEnv(), os.Getenv("CLAUDE_CONFIG_DIR"))
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		return printJSON(out, rows)
	}
	if len(args) > 0 && args[0] == "--history" {
		fmt.Fprint(out, claude.HistoryTable(paths.FromEnv(), time.Now()))
		return 0
	}
	fmt.Fprint(out, claude.UsageTable(paths.FromEnv(), os.Getenv("CLAUDE_CONFIG_DIR"), time.Now()))
	return 0
}

// sessionsUsage is the usage line `baton sessions --help` prints.
const sessionsUsage = "usage: baton sessions [<folder>] [limit] [sinceMs] [--tsv]"

// baton sessions <folder> [limit] [sinceMs] [--tsv]: recent chats of a folder (JSON, or TSV).
func cmdSessions(args []string, out io.Writer) int {
	var pos []string
	tsv := false
	for _, a := range args {
		if a == "--tsv" {
			tsv = true
		} else {
			pos = append(pos, a)
		}
	}
	folder, _ := os.Getwd()
	if len(pos) > 0 && pos[0] != "" {
		folder = pos[0]
	}
	limit, since := 6, int64(0)
	if len(pos) > 1 {
		if n, err := strconv.Atoi(pos[1]); err == nil && n > 0 {
			limit = n
		}
	}
	if len(pos) > 2 {
		since, _ = strconv.ParseInt(pos[2], 10, 64)
	}
	chats := claude.RecentChats(paths.FromEnv(), folder, limit, since)
	if tsv {
		fmt.Fprint(out, claude.ChatsTSV(chats))
		return 0
	}
	if chats == nil {
		chats = []claude.Chat{}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(chats)
	out.Write(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
	return 0
}

// mcpUsage is the usage line `baton mcp --help` prints.
const mcpUsage = "usage: baton mcp [--list | --remove <name>]"

// baton mcp [--list | --remove <name>]: share user-level MCP servers across Claude accounts.
func cmdMCP(args []string, out, errOut io.Writer) int {
	p := paths.FromEnv()
	switch {
	case len(args) > 0 && args[0] == "--list":
		for _, l := range claude.ListMCP(p) {
			fmt.Fprintln(out, l)
		}
		return 0
	case len(args) > 0 && args[0] == "--remove":
		name := ""
		if len(args) > 1 {
			name = args[1]
		}
		if _, err := claude.RemoveMCP(p, name); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintf(out, "Removed MCP server '%s' from all accounts.\n", name)
		return 0
	}
	updated, errs := claude.SyncMCP(p)
	for _, e := range errs {
		fmt.Fprintln(errOut, e)
	}
	if len(updated) > 0 {
		fmt.Fprintf(out, "  MCP servers shared to: %s\n", strings.Join(updated, ", "))
	}
	return 0
}
