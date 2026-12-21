package search

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/paths"
)

// ErrNotFound is returned by Resolve when no chat matches the query.
var ErrNotFound = errors.New("no matching chat")

// AmbiguousError is returned by Resolve when more than one chat matches the query.
type AmbiguousError struct {
	Query   string
	ExactID bool
	Hits    []Hit
}

func (e *AmbiguousError) Error() string {
	if e.ExactID {
		return fmt.Sprintf("multiple chats have id %q", e.Query)
	}
	return fmt.Sprintf("multiple chats match %q", e.Query)
}

func summaryToHit(agent, account, home string, c agents.ChatSummary, snippet string) Hit {
	return Hit{
		Agent:           agent,
		Account:         account,
		ID:              c.ID,
		Title:           c.Title,
		TitleFromPrompt: c.TitleFromPrompt,
		Folder:          c.Folder,
		Snippet:         short(snippet, 100),
		MTime:           c.MTime,
		Path:            c.Path,
		Home:            home,
	}
}

// Resolve finds the single chat matching query (exact chat ID, or search text matching a chat's
// title or requests across Claude, Codex, Copilot, Gemini and OpenCode).
// Exact ID matches are located directly without loading other conversations.
func Resolve(p paths.Paths, query string) (Hit, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return Hit{}, ErrNotFound
	}
	list, err := accounts.Load(p)
	if err != nil {
		return Hit{}, err
	}
	cSources := claudeSources(p, list)

	// Phase 1: direct exact-ID lookup across every configured source (avoids reading unrelated chats).
	var exact []Hit
	addExact := func(agent, account, home string, chats []agents.ChatSummary) {
		for _, c := range chats {
			exact = append(exact, summaryToHit(agent, account, home, c, ""))
		}
	}
	for _, src := range cSources {
		addExact("claude", src.account, src.paths.ClaudeMain, agents.FindClaudeByID(src.paths, q))
	}
	for _, a := range list {
		home := a.Dir
		if home == "" && a.Agent != "claude" {
			home = agents.DefaultHome(a.Agent, p.UserHome)
		}
		switch a.Agent {
		case "codex":
			addExact("codex", a.Name, home, agents.FindCodexByID(home, q))
		case "copilot":
			addExact("copilot", a.Name, home, agents.FindCopilotByID(home, q))
		case "gemini":
			addExact("gemini", a.Name, home, agents.FindGeminiByID(home, q))
		case "opencode":
			addExact("opencode", a.Name, home, agents.FindOpenCodeByID(home, q, scanPerSource))
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	if len(exact) > 1 {
		for i := range exact {
			exact[i].Title, exact[i].Folder = agents.ChatMeta(exact[i].Ref())
		}
		sortHits(exact)
		return Hit{}, &AmbiguousError{Query: q, ExactID: true, Hits: exact}
	}

	// Phase 2: summary search across sources (OpenCode still uses `session list` only, never export).
	lowerQ := strings.ToLower(q)
	var idHits, textHits []Hit
	scan := func(agent, account, home string, chats []agents.ChatSummary) {
		for _, c := range chats {
			if c.ID == q {
				idHits = append(idHits, summaryToHit(agent, account, home, c, firstOr(c.Asks)))
				continue
			}
			if snip, ok := match(c, lowerQ); ok {
				textHits = append(textHits, summaryToHit(agent, account, home, c, snip))
			}
		}
	}
	for _, src := range cSources {
		scan("claude", src.account, src.paths.ClaudeMain, agents.ClaudeChats(src.paths, scanPerSource))
	}
	for _, a := range list {
		home := a.Dir
		if home == "" && a.Agent != "claude" {
			home = agents.DefaultHome(a.Agent, p.UserHome)
		}
		switch a.Agent {
		case "codex":
			scan("codex", a.Name, home, agents.CodexChats(home, scanPerSource))
		case "copilot":
			scan("copilot", a.Name, home, agents.CopilotChats(home, scanPerSource))
		case "gemini":
			scan("gemini", a.Name, home, agents.GeminiChats(home, scanPerSource))
		case "opencode":
			scan("opencode", a.Name, home, agents.OpenCodeChats(home, scanPerSource))
		}
	}
	if len(idHits) == 1 {
		return idHits[0], nil
	}
	if len(idHits) > 1 {
		sortHits(idHits)
		return Hit{}, &AmbiguousError{Query: q, ExactID: true, Hits: idHits}
	}
	if len(textHits) == 0 {
		return Hit{}, ErrNotFound
	}
	if len(textHits) == 1 {
		return textHits[0], nil
	}
	sortHits(textHits)
	return Hit{}, &AmbiguousError{Query: q, ExactID: false, Hits: textHits}
}
