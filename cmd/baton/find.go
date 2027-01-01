package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/launch"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/search"
	"github.com/Onethybeing/baton/internal/spin"
	"github.com/Onethybeing/baton/internal/tui"
)

func ago(ms int64) string {
	d := time.Since(time.UnixMilli(ms))
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

// findUsage is the usage line `baton find --help` prints.
const findUsage = "usage: baton find <text> [--json]   (searches chat titles and your requests in Claude, Codex, Copilot, Gemini and OpenCode)"

// baton find <text>: search chats of every tool, folder and account; in a terminal, pick one to open it.
func cmdFind(args []string, out, errOut io.Writer) int {
	var words []string
	jsonOutput := false
	for i, arg := range args {
		// Only a leading separator with a following query is syntax.
		// A lone or trailing "--" is part of the search text.
		if arg == "--" && len(words) == 0 && i+1 < len(args) {
			words = append(words, args[i+1:]...)
			break
		}
		if arg == "--json" && (i == 0 || i == len(args)-1) {
			jsonOutput = true
		} else {
			words = append(words, arg)
		}
	}
	q := strings.TrimSpace(strings.Join(words, " "))
	if q == "" {
		fmt.Fprintln(errOut, findUsage)
		return 2
	}
	p := paths.FromEnv()
	if jsonOutput {
		hits := search.Search(p, q, 20)
		rows := make([]map[string]any, 0, len(hits))
		for _, h := range hits {
			title := h.Title
			if h.TitleFromPrompt {
				title = ""
			}
			rows = append(rows, map[string]any{
				"agent": h.Agent, "account": h.Account, "id": h.ID,
				"title": title, "folder": h.Folder, "time": h.MTime,
			})
		}
		return printJSON(out, rows)
	}
	stop := spin.Start("Searching chats")
	hits := search.Search(p, q, 20)
	stop()
	if len(hits) == 0 {
		fmt.Fprintf(out, "No chats match %q.\n", q)
		return 1
	}
	label := func(h search.Hit) string {
		title := h.Title
		if title == "" {
			title = h.Snippet
		}
		who := h.Agent
		if h.Account != "" {
			who += "·" + h.Account
		}
		return fmt.Sprintf("%-15s %-42s %-8s %s", who, short(title, 42), ago(h.MTime), h.Folder)
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		for i, h := range hits {
			fmt.Fprintf(out, "%2d. %s\n      %s\n", i+1, label(h), h.Resume())
		}
		return 0
	}
	items := make([]string, len(hits))
	for i, h := range hits {
		items[i] = label(h)
	}
	t := tui.NewTeaTerm()
	i, _ := t.Menu(fmt.Sprintf("Chats matching %q (Enter = open)", q), items, 0, "", "")
	if i < 0 {
		return 0
	}
	return openHit(p, hits[i], out, errOut)
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// openHit reopens a chat in its folder: Claude with the folder rule / last used account, Codex and
// Copilot with the account whose logs hold the chat.
func openHit(p paths.Paths, h search.Hit, out, errOut io.Writer) int {
	if h.Folder == "" { // Gemini records only a hash of the folder
		fmt.Fprintln(out, "Gemini doesn't record the folder of its chats. Open it with:\n  "+h.Resume())
		return 0
	}
	if _, err := os.Stat(h.Folder); err != nil {
		fmt.Fprintf(errOut, "The chat's folder is gone: %s\n", h.Folder)
		return 1
	}
	list, err := accounts.Load(p)
	if err != nil || len(list) == 0 {
		fmt.Fprintf(errOut, "Can't read the account list: %v\n", err)
		return 1
	}
	r := launch.Real{P: p, Out: out, Cwd: h.Folder}
	if h.Agent == "claude" {
		acc := list[0]
		if a, ok := accounts.FolderAccount(list, h.Folder); ok && a.Agent == "claude" {
			acc = a
		} else {
			for _, a := range list {
				if a.Name == accounts.ReadLast(p) && a.Agent == "claude" {
					acc = a
				}
			}
		}
		r.Claude(acc, []string{"--resume", h.ID}, strings.ReplaceAll(launch.UUID(), "-", ""))
		return 0
	}
	for _, a := range list {
		if a.Name != h.Account {
			continue
		}
		t := agents.Table[a.Agent]
		home := a.Dir
		if home == "" {
			home = agents.DefaultHome(a.Agent, p.UserHome)
		}
		resume := []string{"resume", h.ID}
		switch a.Agent {
		case "copilot":
			resume = []string{"--resume=" + h.ID}
		case "gemini":
			resume = []string{"-r", h.ID}
		case "opencode":
			resume = []string{"-s", h.ID}
		}
		if accounts.Norm(home) != accounts.Norm(agents.DefaultHome(a.Agent, p.UserHome)) {
			resume = append(resume, t.Private...) // e.g. OpenCode's own server for a second account
		}
		cmd, err := agents.Command(t.Cmd, resume)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = h.Folder, os.Stdin, os.Stdout, os.Stderr
		if t.HomeIsParent {
			home = filepath.Dir(home)
		}
		cmd.Env = append(os.Environ(), t.HomeEnv+"="+home)
		accounts.WriteLast(p, a.Name)
		launch.RunForeground(cmd)
		return 0
	}
	fmt.Fprintf(errOut, "Account %s no longer exists.\n", h.Account)
	return 1
}
