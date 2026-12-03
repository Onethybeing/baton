// Package launch starts Claude and the other agents as an account and runs the "pass the baton"
// loop: switch account mid-task and keep the same chat (Claude to Claude), or hand over with a note.
package launch

import (
	"crypto/rand"
	"fmt"
	"strings"

	"github.com/Onethybeing/baton/internal/accounts"
)

// SessionArgs choose a chat themselves, so the chat menu is skipped when one is typed.
var SessionArgs = []string{"-c", "--continue", "-r", "--resume", "--session-id", "--fork-session", "--from-pr", "--teleport"}

var sessionValue = map[string]bool{"-r": true, "--resume": true, "--session-id": true, "--from-pr": true, "--teleport": true}

// ValueFlags take a value, so a word after them is that value and not a prompt.
var ValueFlags = []string{"--model", "--effort", "--permission-mode", "--agent", "--add-dir", "--allowedTools", "--allowed-tools",
	"--disallowedTools", "--disallowed-tools", "--tools", "--system-prompt", "--append-system-prompt", "--settings",
	"--setting-sources", "--mcp-config", "-n", "--name", "--fallback-model", "--output-format", "--input-format",
	"--plugin-dir", "--plugin-url", "--max-turns", "--betas", "--json-schema", "--max-budget-usd", "-w", "--worktree", "--debug"}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func nonEmpty(args []string) []string {
	out := []string{}
	for _, a := range args {
		if a != "" {
			out = append(out, a)
		}
	}
	return out
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag || strings.HasPrefix(a, flag+"=") {
			return true
		}
	}
	return false
}

// WithDefaults adds the account's default --model / --effort unless they were typed.
func WithDefaults(acc accounts.Account, args []string) []string {
	out := nonEmpty(args)
	if acc.Effort != "" && !hasFlag(out, "--effort") {
		out = append([]string{"--effort", acc.Effort}, out...)
	}
	if acc.Model != "" && !hasFlag(out, "--model") {
		out = append([]string{"--model", acc.Model}, out...)
	}
	return out
}

// HasSessionArg reports whether a chat-choosing flag was typed.
func HasSessionArg(args []string) bool {
	for _, a := range args {
		if contains(SessionArgs, a) {
			return true
		}
	}
	return false
}

// StripSession removes chat-choosing flags (-c, --resume <id>, ...) so the others survive a switch.
func StripSession(args []string) []string {
	out := []string{}
	skip := false
	for _, a := range args {
		if skip {
			skip = false
			if !strings.HasPrefix(a, "-") {
				continue
			}
		}
		if contains(SessionArgs, a) {
			skip = sessionValue[a]
			continue
		}
		out = append(out, a)
	}
	return out
}

// StripPrompt removes a typed prompt (the last word that isn't a flag or a flag's value),
// so a switch doesn't send it again.
func StripPrompt(args []string) []string {
	l := nonEmpty(args)
	if len(l) == 0 || strings.HasPrefix(l[len(l)-1], "-") {
		return l
	}
	if len(l) >= 2 && contains(ValueFlags, l[len(l)-2]) {
		return l
	}
	return l[:len(l)-1]
}

// ChatChoice is what the chat menu picked: Claude arguments, the chat id (if known) and the mode
// (new | resume | handoff | picker | user for Claude; new | last | pick | handoff for other agents).
type ChatChoice struct {
	Args []string
	ID   string
	Mode string
}

// UUID returns a random version 4 UUID.
func UUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// NewChat builds the Claude arguments for a chat menu action.
func NewChat(mode, id string) ChatChoice {
	switch mode {
	case "new", "handoff":
		id = UUID()
		return ChatChoice{Args: []string{"--session-id", id}, ID: id, Mode: mode}
	case "resume":
		return ChatChoice{Args: []string{"--resume", id}, ID: id, Mode: mode}
	default:
		return ChatChoice{Args: []string{"--resume"}, Mode: "picker"}
	}
}
