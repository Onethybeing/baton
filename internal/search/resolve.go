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

type agentSource struct {
	agent   string
	account string
	home    string
}

func nonClaudeSources(p paths.Paths, list []accounts.Account) []agentSource {
	var out []agentSource
	seen := map[string]bool{}
	for _, a := range list {
		if a.Agent == "" || a.Agent == "claude" {
			continue
		}
		home := a.Dir
		if home == "" {
			home = agents.DefaultHome(a.Agent, p.UserHome)
		}
		key := a.Agent + "\x00" + accounts.Norm(home)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, agentSource{agent: a.Agent, account: a.Name, home: home})
	}
	return out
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
	otherSources := nonClaudeSources(p, list)
	openCodeChats := make([][]agents.ChatSummary, len(otherSources))

	// Phase 1: direct exact-ID lookup across every configured source (avoids reading unrelated chat bodies).
	var exact []Hit
	addExact := func(agent, account, home string, chats []agents.ChatSummary) {
		for _, c := range chats {
			exact = append(exact, summaryToHit(agent, account, home, c, ""))
		}
	}
	for _, src := range cSources {
		addExact("claude", src.account, src.paths.ClaudeMain, agents.FindClaudeByID(src.paths, q))
	}
	for i, src := range otherSources {
		switch src.agent {
		case "codex":
			addExact("codex", src.account, src.home, agents.FindCodexByID(src.home, q))
		case "copilot":
			addExact("copilot", src.account, src.home, agents.FindCopilotByID(src.home, q))
		case "gemini":
			addExact("gemini", src.account, src.home, agents.FindGeminiByID(src.home, q))
		case "opencode":
			chats, err := agents.ListOpenCodeChats(src.home, 0)
			if err != nil {
				return Hit{}, fmt.Errorf("opencode account %q: %w", src.account, err)
			}
			openCodeChats[i] = chats
			for _, c := range chats {
				if c.ID == q {
					exact = append(exact, summaryToHit("opencode", src.account, src.home, c, ""))
				}
			}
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

	// Phase 2: unbounded summary search across all eligible chats (OpenCode reuses Phase 1's list).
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
		scan("claude", src.account, src.paths.ClaudeMain, agents.ClaudeChats(src.paths, 0))
	}
	for i, src := range otherSources {
		switch src.agent {
		case "codex":
			scan("codex", src.account, src.home, agents.CodexChats(src.home, 0))
		case "copilot":
			scan("copilot", src.account, src.home, agents.CopilotChats(src.home, 0))
		case "gemini":
			scan("gemini", src.account, src.home, agents.GeminiChats(src.home, 0))
		case "opencode":
			scan("opencode", src.account, src.home, openCodeChats[i])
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
