package fanout

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/launch"
	"github.com/Onethybeing/baton/internal/notify"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/proc"
	"github.com/Onethybeing/baton/internal/share"
)

// SelfExe is the baton binary that runs the worker wrappers (`baton fan run ...`); tests point it
// at a freshly built binary.
var SelfExe, _ = os.Executable()

const (
	prompt       = "Read .fanout/WORKER.md and follow it."
	resumePrompt = "Continue: follow .fanout/WORKER.md until your task is done."
)

func childEnv(set map[string]string) []string {
	same := func(a, b string) bool {
		if runtime.GOOS == "windows" {
			return strings.EqualFold(a, b)
		}
		return a == b
	}
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		drop := false
		for name := range set {
			drop = drop || same(k, name)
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

// WorkerCommand builds the command for a worker. Background (headless, auto-edit only inside the
// worktree): Claude -p with acceptEdits + Bash, Codex exec in the workspace-write sandbox, Copilot -p
// with --allow-all-tools. Interactive: the normal tool, same chat when resuming.
func WorkerCommand(p paths.Paths, r *Run, t Task, interactive, resume bool, sid string) (*exec.Cmd, accounts.Account, error) {
	acc, ok := account(p, t.Account)
	if !ok {
		return nil, acc, fmt.Errorf("account '%s' no longer exists", t.Account)
	}
	set := map[string]string{"BATON_FANOUT": r.ID + "/" + string(t.ID), "CLAUDECODE": "", "CLAUDE_CONFIG_DIR": ""}
	model := t.Model
	if model == "" {
		model = acc.Model
	}
	var name string
	var args []string
	if acc.Agent == "claude" {
		set["CLAUDE_CONFIG_DIR"] = acc.Dir
		set["CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG"] = "1" // shared chats belong to every account; without this `claude -p` stops (Claude Code 2.1.341+)
		name = "claude"
		auto := []string{"--output-format", "stream-json", "--verbose", "--permission-mode", "acceptEdits", "--allowedTools", "Bash"}
		switch {
		case interactive && resume:
			args = []string{"--resume", sid}
		case interactive:
			args = []string{prompt, "--session-id", sid}
		case resume:
			args = append([]string{"-p", resumePrompt, "--resume", sid}, auto...)
		default:
			args = append([]string{"-p", prompt, "--session-id", sid}, auto...)
		}
		if model != "" {
			args = append(args, "--model", model)
		}
	} else {
		ag, ok := agents.Table[acc.Agent]
		if !ok {
			return nil, acc, fmt.Errorf("unknown agent '%s'", acc.Agent)
		}
		home := acc.Dir
		if home == "" {
			home = agents.DefaultHome(acc.Agent, p.UserHome)
		}
		if ag.HomeIsParent {
			set[ag.HomeEnv] = filepath.Dir(home) // GEMINI_CLI_HOME holds .gemini
		} else {
			set[ag.HomeEnv] = home
		}
		name = ag.Cmd
		var m []string
		if model != "" && ag.Model != nil {
			m = ag.Model(model)
		}
		var private []string // a non-default account runs its own server (OpenCode)
		if accounts.Norm(home) != accounts.Norm(agents.DefaultHome(acc.Agent, p.UserHome)) {
			private = ag.Private
		}
		pr := prompt
		if resume {
			pr = resumePrompt
		}
		if acc.Agent == "codex" {
			switch {
			case interactive && resume && sid != "":
				args = append([]string{"resume", sid}, m...)
			case interactive:
				args = append(m, pr)
			case resume && sid != "":
				args = append(append([]string{"exec", "resume", "--json", "-c", "sandbox_mode=workspace-write"}, m...), sid, resumePrompt)
			default:
				args = append(append([]string{"exec", "--json", "-s", "workspace-write"}, m...), pr)
			}
		} else if acc.Agent == "opencode" {
			switch {
			case interactive && resume && sid != "":
				args = append([]string{"-s", sid}, private...)
			case interactive:
				args = append(append([]string{}, private...), "--prompt", pr)
			default: // background: edits and commands allowed, only inside the worker's worktree
				args = []string{"run", "--auto", "--format", "json"}
				if model != "" {
					args = append(args, "-m", model)
				}
				if resume && sid != "" {
					args = append(args, "-s", sid)
				}
				args = append(append(args, private...), pr)
			}
		} else if acc.Agent == "gemini" {
			// no --skip-trust: that would also trust the repo's own .gemini settings (MCP servers) unasked
			auto := []string{"--approval-mode=yolo", "--output-format", "stream-json"} // only inside the worker's worktree
			switch {
			case interactive && resume && sid != "":
				args = append(append([]string{}, m...), "-r", sid)
			case interactive:
				args = append(append([]string{}, m...), "-i", pr)
			case resume && sid != "":
				args = append(append(append([]string{}, m...), "-r", sid, "-p", resumePrompt), auto...)
			default:
				args = append(append(append([]string{}, m...), "-p", pr), auto...)
			}
		} else { // copilot
			var rs []string
			if resume && sid != "" {
				rs = []string{"--resume=" + sid}
			}
			if interactive {
				args = append(rs, m...)
				if !(resume && sid != "") {
					args = append(args, "-i", pr)
				}
			} else {
				args = append(append(rs, m...), "-p", pr, "--allow-all-tools", "--no-ask-user", "--output-format", "json")
			}
		}
	}
	cmd, err := agents.Command(name, args)
	if err != nil {
		return nil, acc, fmt.Errorf("could not start %s: %v", name, err)
	}
	cmd.Env = childEnv(set)
	cmd.Dir = r.Worktree(t.ID)
	return cmd, acc, nil
}

func findSid(p paths.Paths, r *Run, t Task, acc accounts.Account) string {
	if acc.Agent == "claude" {
		return r.State(t.ID).SessionID
	}
	home := acc.Dir
	if home == "" {
		home = agents.DefaultHome(acc.Agent, p.UserHome)
	}
	if c, ok := agents.LastChat(acc.Agent, home, r.Worktree(t.ID)); ok {
		return c.ID
	}
	return ""
}

func spawnDetached(args ...string) error {
	cmd := exec.Command(SelfExe, args...)
	if err := startDetached(cmd); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// RunWorker is the wrapper behind `baton fan run`: it runs the worker (detached in the background,
// or in a terminal pane with -i) and records its state when it ends.
func RunWorker(p paths.Paths, runID, id string, interactive, resume bool, out io.Writer) error {
	dir, err := FindRun(p, runID)
	if err != nil {
		return err
	}
	r, err := LoadRun(dir)
	if err != nil {
		return err
	}
	t, ok := r.Task(id)
	if !ok {
		return fmt.Errorf("no task %s", id)
	}
	acc, _ := account(p, t.Account)
	if acc.Agent == "claude" && acc.Dir != "" { // links added by a newer baton (e.g. rules) before the first launch
		if _, err := share.Sync(p, acc.Dir); err != nil {
			fmt.Fprintf(out, "note: %v\n", err)
		}
	}
	st := r.State(t.ID)
	sid := st.SessionID
	if acc.Agent == "claude" && sid == "" {
		sid = launch.UUID()
	}
	cmd, acc, err := WorkerCommand(p, r, t, interactive, shouldResume(acc.Agent, st.SessionID, resume), sid)
	if err != nil {
		r.SetState(t.ID, func(s *State) { s.Status, s.Note, s.EndedAt = "failed", err.Error(), time.Now().UnixMilli() })
		notifyEnd(p, r, t)
		return err
	}
	status, mode := "working", "bg"
	if interactive {
		status, mode = "in terminal", "tabs"
	}
	r.SetState(t.ID, func(s *State) {
		s.Status, s.Pid, s.Mode, s.SessionID, s.EndedAt, s.Exit, s.Note = status, os.Getpid(), mode, sid, 0, nil, ""
		if s.StartedAt == 0 {
			s.StartedAt = time.Now().UnixMilli()
		}
	})
	if !interactive {
		os.MkdirAll(filepath.Dir(r.LogFile(t.ID)), 0o755)
		log, err := os.OpenFile(r.LogFile(t.ID), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		defer log.Close()
		cmd.Stdout, cmd.Stderr = log, log
		hideWindow(cmd)
		if err := cmd.Start(); err != nil {
			r.SetState(t.ID, func(s *State) {
				s.Status, s.Note, s.EndedAt = "failed", "could not start: "+err.Error(), time.Now().UnixMilli()
			})
			notifyEnd(p, r, t)
			return err
		}
		r.SetState(t.ID, func(s *State) { s.ChildPid = cmd.Process.Pid })
		werr := cmd.Wait()
		now := r.State(t.ID)
		if now.Pid != os.Getpid() || now.Status != "working" {
			return nil // stopped, or moved to a terminal
		}
		code := exitCode(werr)
		found := findSid(p, r, t, acc)
		r.SetState(t.ID, func(s *State) {
			s.Exit, s.EndedAt = &code, time.Now().UnixMilli()
			switch {
			case fileExists(r.ResultFile(t.ID)):
				s.Status = "done"
			case code == 0:
				s.Status = "no result"
			default:
				s.Status = "failed"
			}
			if acc.Agent == "gemini" && code == geminiUntrusted {
				s.Note = "Gemini does not trust this folder. Trust " + filepath.Join(p.BatonHome, "fanout") +
					" once (run gemini there and choose to trust it), or run this worker in a visible terminal"
			}
			if found != "" {
				s.SessionID = found
			}
		})
		notifyEnd(p, r, t)
		return nil
	}

	width := 80
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		width = min(w, 100)
	}
	line := strings.Repeat("─", width)
	fmt.Fprintf(out, "%s%s\n %sWorker %s · %s%s%s · %s/%s   %s%s%s\n", cC, line, cB, t.ID, t.Title, cR, cC, acc.Agent, acc.Name, cDim, r.Worktree(t.ID), cR)
	fmt.Fprintf(out, "%s%s Same chat as in the background. Exit the agent when you are done (or to send it back to the background).%s\n%s%s%s\n", cC, cDim, cR, cC, line, cR)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	werr := launch.RunForeground(cmd)
	if isStartError(werr) {
		r.SetState(t.ID, func(s *State) {
			s.Status, s.Note, s.EndedAt = "failed", "could not start: "+werr.Error(), time.Now().UnixMilli()
		})
		notifyEnd(p, r, t)
		fmt.Fprintf(out, "%sCould not start %s: %v%s\n", cRed, acc.Agent, werr, cR)
		time.Sleep(3 * time.Second)
		return werr
	}
	code := exitCode(werr)
	found := findSid(p, r, t, acc)
	if found == "" {
		found = sid
	}
	if fileExists(r.ResultFile(t.ID)) {
		r.SetState(t.ID, func(s *State) {
			s.Status, s.Exit, s.EndedAt, s.SessionID = "done", &code, time.Now().UnixMilli(), found
		})
		fmt.Fprintf(out, "\n%s✔ Worker %s wrote its result. You can close this pane.%s\n", cG, t.ID, cR)
		time.Sleep(1500 * time.Millisecond)
		return nil
	}
	r.SetState(t.ID, func(s *State) { s.SessionID = found })
	fmt.Fprintf(out, "\n%sWorker %s has no result yet.%s  [b] keep it running in the background   [Enter] leave it stopped ", cY, t.ID, cR)
	if k := readKey(); k == 'b' || k == 'B' {
		r.SetState(t.ID, func(s *State) { s.Status = "starting" })
		spawnDetached("fan", "run", r.ID, string(t.ID), "--resume")
		fmt.Fprintf(out, "\n%sMoved to the background. Watch it with: baton fan%s\n", cG, cR)
	} else {
		r.SetState(t.ID, func(s *State) { s.Status, s.Exit, s.EndedAt = "stopped", &code, time.Now().UnixMilli() })
		fmt.Fprintln(out, "\nStopped. Restart it later from the dashboard (baton fan, key t).")
	}
	time.Sleep(1200 * time.Millisecond)
	return nil
}

// notifyEnd tells the user (when notifications are on) how a worker ended.
func notifyEnd(p paths.Paths, r *Run, t Task) {
	notify.Send(p, "baton fan", fmt.Sprintf("Worker %s · %s: %s (%s)", t.ID, t.Title, r.State(t.ID).Status, r.ID))
}

// shouldResume: a Claude worker can only be resumed when a chat id was recorded (a fresh id would
// make `claude --resume` fail); Codex/Copilot resume by the chat found in their logs.
func shouldResume(agent, savedSid string, resume bool) bool {
	return resume && (savedSid != "" || agent != "claude")
}

// isStartError: the tool never ran (not found, no permission), as opposed to exiting with a code.
// geminiUntrusted: Gemini CLI's exit code for "not running in a trusted directory" (headless, v0.72).
const geminiUntrusted = 55

func isStartError(err error) bool {
	var ee *exec.ExitError
	return err != nil && !errors.As(err, &ee)
}

func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	if err != nil {
		return -1
	}
	return 0
}

func readKey() rune {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return 0
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		return 0
	}
	defer term.Restore(fd, old)
	b := make([]byte, 1)
	if n, _ := os.Stdin.Read(b); n == 0 {
		return 0
	}
	return rune(b[0])
}

func fileExists(f string) bool { _, err := os.Stat(f); return err == nil }

// Stop marks a worker stopped and ends its processes.
func Stop(r *Run, id ID) {
	s := r.State(id)
	r.SetState(id, func(st *State) { st.Status, st.EndedAt = "stopped", time.Now().UnixMilli() })
	killTree(s.Pid)
	killTree(s.ChildPid)
}

// LiveState: the saved state, but an active worker whose process is gone shows as failed.
func LiveState(r *Run, id ID) State {
	s := r.State(id)
	if Active[s.Status] && s.Pid != 0 && !proc.Alive(s.Pid) && time.Now().UnixMilli()-s.StartedAt > 5000 {
		s.Status, s.Note = "failed", "worker process ended unexpectedly"
	}
	return s
}

// MoveToTerminal stops a background worker and reopens it in a terminal with the same chat.
func MoveToTerminal(r *Run, id ID) string {
	s := LiveState(r, id)
	if s.Status == "in terminal" {
		return "Already open in a terminal."
	}
	if !fileExists(r.Worktree(id)) {
		return "This worker has not started yet."
	}
	// pid cleared until the terminal's wrapper writes its own, so the killed pid isn't read as a crash
	r.SetState(id, func(st *State) { st.Status, st.Pid, st.ChildPid = "in terminal", 0, 0 })
	if s.Status == "working" || s.Status == "starting" {
		killTree(s.Pid)
		killTree(s.ChildPid)
	}
	return OpenTerminals(r, []ID{id}, false, s.SessionID != "" || s.Status != "planned")
}

// Start creates the worktrees and starts the workers: mode bg (headless) or tabs (terminals).
func Start(p paths.Paths, r *Run, mode string, force bool, w io.Writer) error {
	if !PrintPlan(p, r, w) {
		return errors.New("fix the plan first")
	}
	for _, t := range r.Tasks {
		if r.State(t.ID).Status != "planned" && !force {
			return errors.New("this run was already started. Watch it with: baton fan")
		}
	}
	excludeFanoutDir(r.Repo)
	for _, t := range r.Tasks {
		if err := addWorktree(r, t); err != nil {
			return err
		}
		r.SetState(t.ID, func(s *State) { s.Status, s.Mode = "starting", mode })
	}
	if mode == "tabs" {
		ids := make([]ID, len(r.Tasks))
		for i, t := range r.Tasks {
			ids[i] = t.ID
		}
		fmt.Fprintln(w, "\n"+OpenTerminals(r, ids, true, false))
	} else {
		for _, t := range r.Tasks {
			if err := spawnDetached("fan", "run", r.ID, string(t.ID)); err != nil {
				return err
			}
		}
		fmt.Fprintf(w, "\nStarted %d workers in the background. Dashboard: baton fan\n", len(r.Tasks))
	}
	fmt.Fprintf(w, "Status for the lead: ~/.baton/bin/baton fan status %s   (or: wait %s)\n", r.ID, r.ID)
	return nil
}
