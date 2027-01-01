// Package search finds chats for baton find and baton export.
package search

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/share"
)

// Hit is one matching chat.
type Hit struct {
	Agent, Account  string // Account: the account whose logs hold it ('' for shared Claude history)
	ID, Title       string
	Folder, Snippet string
	MTime           int64
	TitleFromPrompt bool   `json:"-"`
	Path            string `json:"-"`
	Home            string `json:"-"`
}

// Ref converts a Hit to an agents.ChatRef for reading its full transcript directly.
func (h Hit) Ref() agents.ChatRef {
	return agents.ChatRef{
		Agent:   h.Agent,
		Account: h.Account,
		ID:      h.ID,
		Title:   h.Title,
		Folder:  h.Folder,
		Path:    h.Path,
		Home:    h.Home,
		MTime:   h.MTime,
	}
}

// how many chats per source are read: plenty for "find that chat", bounded for big histories.
const scanPerSource = 400

func match(c agents.ChatSummary, q string) (string, bool) {
	if strings.Contains(strings.ToLower(c.Title), q) {
		return firstOr(c.Asks), true
	}
	for _, a := range c.Asks {
		if strings.Contains(strings.ToLower(a), q) {
			return a, true
		}
	}
	return "", false
}

func firstOr(a []string) string {
	if len(a) > 0 {
		return a[0]
	}
	return ""
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

type claudeSource struct {
	account string
	paths   paths.Paths
}

func claudeSources(p paths.Paths, list []accounts.Account) []claudeSource {
	sources := []claudeSource{{account: "", paths: p}}
	seen := map[string]bool{accounts.Norm(p.ClaudeMain): true}
	for _, a := range list {
		if a.Agent != "" && a.Agent != "claude" {
			continue
		}
		cp := share.ChatPaths(p, a)
		root := accounts.Norm(cp.ClaudeMain)
		if !seen[root] {
			seen[root] = true
			sources = append(sources, claudeSource{account: a.Name, paths: cp})
		}
	}
	return sources
}

func sortHits(hits []Hit) {
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].MTime != hits[j].MTime {
			return hits[i].MTime > hits[j].MTime
		}
		if hits[i].Agent != hits[j].Agent {
			return hits[i].Agent < hits[j].Agent
		}
		if hits[i].Account != hits[j].Account {
			return hits[i].Account < hits[j].Account
		}
		if hits[i].ID != hits[j].ID {
			return hits[i].ID < hits[j].ID
		}
		if hits[i].Folder != hits[j].Folder {
			return hits[i].Folder < hits[j].Folder
		}
		return hits[i].Path < hits[j].Path
	})
}

// Search returns up to limit chats whose title or one of the requests contains query (any case),
// newest first.
func Search(p paths.Paths, query string, limit int) []Hit {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var hits []Hit
	add := func(agent, account string, chats []agents.ChatSummary) {
		for _, c := range chats {
			if snip, ok := match(c, q); ok {
				hits = append(hits, Hit{Agent: agent, Account: account, ID: c.ID, Title: c.Title,
					TitleFromPrompt: c.TitleFromPrompt, Folder: c.Folder, Snippet: short(snip, 100), MTime: c.MTime})
			}
		}
	}
	add("claude", "", agents.ClaudeChats(p, scanPerSource))
	list, _ := accounts.Load(p)
	for _, a := range list {
		home := a.Dir
		if home == "" && a.Agent != "claude" {
			home = agents.DefaultHome(a.Agent, p.UserHome)
		}
		switch a.Agent {
		case "codex":
			add("codex", a.Name, agents.CodexChats(home, scanPerSource))
		case "copilot":
			add("copilot", a.Name, agents.CopilotChats(home, scanPerSource))
		case "gemini":
			add("gemini", a.Name, agents.GeminiChats(home, scanPerSource))
		case "opencode": // OpenCode lists one folder at a time: the current one
			add("opencode", a.Name, agents.OpenCodeChats(home, scanPerSource))
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].MTime > hits[j].MTime })
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// Resume is the command that reopens the chat.
func (h Hit) Resume() string {
	folder := `"` + h.Folder + `"`
	switch h.Agent {
	case "codex":
		return fmt.Sprintf("cd %s; baton   (pick %s, then Pick from codex's list: %s)", folder, h.Account, h.ID)
	case "copilot":
		return fmt.Sprintf("cd %s; baton   (pick %s, then Pick from copilot's list: %s)", folder, h.Account, h.ID)
	case "gemini":
		return fmt.Sprintf("cd <project folder>; baton   (pick %s, then type /resume and choose %s)", h.Account, h.ID)
	case "opencode":
		return fmt.Sprintf("cd %s; baton   (pick %s, then pick %s in OpenCode's session list)", folder, h.Account, h.ID)
	}
	return fmt.Sprintf("cd %s; baton --resume %s", folder, h.ID)
}
