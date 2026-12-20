package launch

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/share"
	"github.com/Onethybeing/baton/internal/spin"
)

const (
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
	red    = "\x1b[31m"
	dim    = "\x1b[90m"
	reset  = "\x1b[0m"
)

// Real starts the actual tools in folder Cwd and prints its messages to Out.
type Real struct {
	P   paths.Paths
	Out io.Writer
	Cwd string
}

// childEnv copies base with set applied; an empty value removes the variable
// (names compare case-insensitively on Windows).
func childEnv(base []string, set map[string]string) []string {
	same := func(a, b string) bool {
		if runtime.GOOS == "windows" {
			return strings.EqualFold(a, b)
		}
		return a == b
	}
	out := []string{}
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		drop := false
		for name := range set {
			if same(k, name) {
				drop = true
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	for k, v := range set {
		if v != "" {
			out = append(out, k+"="+v)
		}
	}
	return out
}

// mcpNotes: what MCP sharing did at launch (errors in red, so a locked account is noticed).
func mcpNotes(updated []string, errs []error) []string {
	var out []string
	if len(updated) > 0 {
		out = append(out, fmt.Sprintf("%s  MCP servers shared to: %s%s", dim, strings.Join(updated, ", "), reset))
	}
	for _, e := range errs {
		out = append(out, fmt.Sprintf("%s  %v%s", red, e, reset))
	}
	return out
}

func (r Real) title(t string) { fmt.Fprintf(r.Out, "\x1b]0;%s\x07", t) }

func (r Real) run(name string, args, env []string) {
	cmd, err := agents.Command(name, args)
	if err != nil {
		fmt.Fprintf(r.Out, "%s  Could not start %s: %v%s\n", red, name, err, reset)
		return
	}
	cmd.Env, cmd.Dir = env, r.Cwd
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	RunForeground(cmd)
}

// Claude links the shared folders, shares MCP servers, adds the account's defaults and starts
// Claude as acc; runID lets the status line report which chat this run used.
func (r Real) Claude(acc accounts.Account, args []string, runID string) {
	stop := spin.Start("Preparing " + acc.Name)
	notes, err := share.Sync(r.P, acc.Dir)
	updated, mcpErrs := claude.SyncMCP(r.P)
	stop()
	for _, n := range notes {
		fmt.Fprintf(r.Out, "%s  %s%s\n", yellow, n, reset)
	}
	if err != nil {
		fmt.Fprintf(r.Out, "%s  Could not link shared folders: %v%s\n", red, err, reset)
	}
	for _, n := range mcpNotes(updated, mcpErrs) {
		fmt.Fprintln(r.Out, n)
	}
	args = WithDefaults(acc, args)
	accounts.WriteLast(r.P, acc.Name)
	if accounts.Email(r.P, acc) == "" {
		fmt.Fprintf(r.Out, "\n%s '%s' is not logged in yet. In Claude, type /login and choose your subscription.\n"+
			" Your browser is probably signed in to another Claude account, so:\n"+
			"   1. Do NOT use the page that opens automatically (close it).\n"+
			"   2. Copy the login link Claude prints, open a Private/Incognito window\n"+
			"      (Ctrl+Shift+N in Chrome/Edge), paste it, and sign in to the NEW account.\n"+
			"   3. If Claude asks for a code, paste it back here.\n"+
			" Your other accounts stay logged in.%s\n\n", yellow, acc.Name, reset)
	}
	// The "session belongs to another account" dialog would interrupt every switch (Claude Code 2.1.333+).
	env := childEnv(os.Environ(), map[string]string{"CLAUDE_CONFIG_DIR": acc.Dir, "BATON_RUN_ID": runID, "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG": "1"})
	r.title("Claude - " + acc.Name)
	fmt.Fprintf(r.Out, "%s Starting Claude as '%s'...%s\n", green, acc.Name, reset)
	r.run("claude", args, env)
	r.title("baton")
}

// Agent starts Codex / Copilot as acc. mode: new | last | pick.
func (r Real) Agent(acc accounts.Account, mode, prompt string) {
	accounts.WriteLast(r.P, acc.Name)
	name, kv, args := agents.Launch(acc.Agent, acc.Dir, acc.Model, acc.Effort, mode, prompt, r.P.UserHome)
	env := childEnv(os.Environ(), map[string]string{kv[0]: kv[1]})
	r.title(acc.Agent + " - " + acc.Name)
	fmt.Fprintf(r.Out, "%s Starting %s as '%s'...%s\n", green, acc.Agent, acc.Name, reset)
	r.run(name, args, env)
	r.title("baton")
}

// UsedChat: the chat a Claude run used (see Runner).
func (r Real) UsedChat(runID string, startedMs int64, chosenID string) (string, bool) {
	f := filepath.Join(r.P.BatonHome, "runs", runID+".txt")
	if b, err := fsx.ReadFile(f); err == nil {
		os.Remove(f)
		if id := strings.TrimSpace(string(b)); id != "" {
			return id, false
		}
	}
	if chosenID != "" {
		return chosenID, false
	}
	if c := claude.RecentChats(r.P, r.Cwd, 1, startedMs-2000); len(c) > 0 {
		return c[0].ID, true
	}
	return "", false
}

// Handoff writes the notes for the next tool and returns its prompt.
func (r Real) Handoff(prev accounts.Account, usedID string) string {
	prompt, err := agents.Handoff(share.ChatPaths(r.P, prev), r.Cwd, prev.Agent, prev.Name, usedID, prev.Dir)
	if err != nil {
		fmt.Fprintf(r.Out, "%s  Could not write the handoff notes: %v%s\n", red, err, reset)
	}
	return prompt
}
