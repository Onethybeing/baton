package agents

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/ledger"
	"github.com/Onethybeing/baton/internal/paths"
)

// git runs git in dir; trimmed stdout, or empty on failure (as agents.js).
func git(dir string, args ...string) string {
	out, err := gitCmd(dir, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func gitCmd(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	hide(cmd)
	return cmd
}

var (
	reSpaces   = regexp.MustCompile(`\s+`)
	reLeadDash = regexp.MustCompile(`^-+`)
)

func firstRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// HandoffFile is where the note for folder is written.
func HandoffFile(p paths.Paths, folder string) string {
	name := reLeadDash.ReplaceAllString(reNonAlnum.ReplaceAllString(folder, "-"), "")
	return filepath.Join(p.BatonHome, "handoffs", name+".md")
}

// Handoff writes ~/.baton/handoffs/<folder>.md for the next agent and returns its prompt.
// Claude: the given chat. Codex / Copilot: their newest chat in folder, read from their own logs
// in fromDir (empty = the tool's default home). The text matches the old agents.js exactly.
func Handoff(p paths.Paths, folder, fromAgent, fromAccount, chatID, fromDir string) (string, error) {
	if abs, err := filepath.Abs(folder); err == nil {
		folder = abs
	}
	home := fromDir
	if home == "" {
		if a, ok := Table[fromAgent]; ok {
			home = filepath.Join(p.UserHome, a.Home)
		}
	}
	var chat ChatSummary
	var ok bool
	switch fromAgent {
	case "claude":
		chat, ok = ClaudeChat(p, folder, chatID)
	case "codex", "copilot", "gemini", "opencode":
		chat, ok = LastChat(fromAgent, home, folder)
	}
	out := []string{fmt.Sprintf("# Handoff from %s (account: %s)", fromAgent, fromAccount), "",
		"Folder: " + folder, "Written: " + time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), ""}
	if ok {
		title := chat.Title
		if title == "" {
			title = "(untitled)"
		}
		out = append(out, fmt.Sprintf("## Last %s chat: %s", fromAgent, title), "", "### Recent requests")
		for _, a := range chat.Asks {
			out = append(out, "- "+firstRunes(reSpaces.ReplaceAllString(a, " "), 400))
		}
		out = append(out, "")
		if chat.Reply != "" {
			out = append(out, "### Last reply (start)", "", chat.Reply, "")
		}
	} else {
		out = append(out, fmt.Sprintf("No %s chat was found for this folder, so only the repository state is below.", fromAgent), "")
	}
	status := git(folder, "status", "--short")
	if git(folder, "rev-parse", "--is-inside-work-tree") == "true" {
		lines := strings.Split(status, "\n")
		if len(lines) > 40 {
			lines = lines[:40]
		}
		changed := strings.Join(lines, "\n")
		if changed == "" {
			changed = "(clean)"
		}
		out = append(out, "## Repository state", "", "### Changed files (git status)", "```", changed, "```", "")
		out = append(out, "### Diff size", "```", or(git(folder, "diff", "--stat"), "(none)"), "```", "")
		out = append(out, "### Recent commits", "```", or(git(folder, "log", "--oneline", "-5"), "(none)"), "```", "")
	}
	// the shared project memory: this handoff joins the chain, then the whole context goes in the note
	what := "(no chat found)"
	if ok {
		what = or(chat.Title, "(untitled)")
		if len(chat.Asks) > 0 {
			what += ": " + firstRunes(reSpaces.ReplaceAllString(chat.Asks[len(chat.Asks)-1], " "), 160)
		}
	}
	if _, err := ledger.Add(p, folder, "handoff", what, fmt.Sprintf("%s (%s)", fromAgent, fromAccount), time.Now()); err != nil {
		out = append(out, "(This handoff could not be added to the project context: "+err.Error()+")", "")
	}
	if ctx := ledger.Render(p, folder); ctx != "" {
		out = append(out, "## Project context (shared by every tool)", "",
			strings.ReplaceAll(strings.TrimRight(ctx, "\n"), "## ", "### "), "",
		)
	}
	// What matters most goes first and last: models read the middle of long notes worst (Liu et al.,
	// "Lost in the Middle", TACL 2024), and restating open work at the end keeps it in focus (Manus).
	open := ledger.OpenTodos(p, folder)
	latest, changed := "", 0
	if ok && len(chat.Asks) > 0 {
		latest = firstRunes(reSpaces.ReplaceAllString(chat.Asks[len(chat.Asks)-1], " "), 300)
	}
	for _, l := range strings.Split(status, "\n") {
		if strings.TrimSpace(l) != "" {
			changed++
		}
	}
	summary := []string{"## Where things stand", ""}
	if latest != "" {
		summary = append(summary, "- Latest request: "+latest)
	}
	summary = append(summary, fmt.Sprintf("- %d open todo%s, %d changed file%s", len(open), plural(len(open)), changed, plural(changed)), "")
	out = append(out[:5:5], append(summary, out[5:]...)...)
	out = append(out, "## Before you start", "")
	for _, e := range open {
		out = append(out, fmt.Sprintf("- [ ] #%d %s", e.ID, e.Text))
	}
	if latest != "" {
		out = append(out, "", "Continue from the latest request: "+latest)
	}
	out = append(out, "", "Record new decisions, todos and gotchas with `baton note decision|todo|gotcha <text>` (close a todo: `baton note done <n>`), so the next tool sees them.", "")
	f := HandoffFile(p, folder)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return "", err
	}
	if err := fsx.WriteAtomic(f, []byte(strings.Join(out, "\n"))); err != nil {
		return "", err
	}
	return "Continue the work in this folder. Read the handoff notes from the previous coding agent first: " + f, nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func or(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
