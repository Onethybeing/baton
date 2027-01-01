package main

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/live"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/proc"
)

// psUsage is the usage line `baton ps --help` prints.
const psUsage = "usage: baton ps [--json]"

// baton ps [--json]: running Claude Code sessions of every account, the ones that need you first.
func cmdPs(args []string, out, errOut io.Writer) int {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		fmt.Fprintln(errOut, psUsage)
		return 2
	}
	p := paths.FromEnv()
	list, err := accounts.Load(p)
	if err != nil { // listing main only would hide other accounts' sessions
		fmt.Fprintln(errOut, err)
		return 1
	}
	dirs := map[string]string{}
	for _, a := range list {
		if a.Agent != "" && a.Agent != "claude" {
			continue
		}
		d := a.Dir
		if d == "" {
			d = p.ClaudeMain
		}
		dirs[a.Name] = d
	}
	if len(dirs) == 0 {
		dirs["main"] = p.ClaudeMain
	}
	rows := live.Read(dirs, proc.Alive)
	if asJSON {
		if rows == nil {
			rows = []live.Session{}
		}
		return printJSON(out, rows)
	}
	if len(rows) == 0 {
		fmt.Fprintln(out, "No Claude Code sessions are running.")
		return 0
	}
	needs := 0
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "Account\tState\tChat\tFolder\tActive")
	for _, r := range rows {
		if r.NeedsYou {
			needs++
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", tableCell(r.Account), r.State, tableCell(clip(r.Name, 40)), tableCell(r.Folder), sinceText(time.Since(r.Updated)))
	}
	summary := fmt.Sprintf("\n%d running, %d need you.\n", len(rows), needs)
	switch needs {
	case 0:
		summary = fmt.Sprintf("\n%d running, none needs you.\n", len(rows))
	case 1:
		summary = fmt.Sprintf("\n%d running, 1 needs you.\n", len(rows))
	}
	if err := tw.Flush(); err != nil {
		return 1
	}
	if _, err := fmt.Fprint(out, summary); err != nil {
		return 1
	}
	return 0
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func sinceText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}
