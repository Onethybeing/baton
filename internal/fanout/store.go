// Package fanout splits one task across accounts and coding agents, each worker in its own git
// worktree: run state, plan checks, worktrees, worker processes, terminals, collect and cleanup.
// Same files, branch names and outputs as the old fanout.js.
package fanout

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// ID accepts a number or a string in plan.json ("id": 1 or "id": "api").
type ID string

func (i *ID) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*i = ID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*i = ID(n.String())
	return nil
}

// Task is one worker's part of the plan.
type Task struct {
	ID      ID       `json:"id"`
	Title   string   `json:"title"`
	Owns    []string `json:"owns"`
	Account string   `json:"account"`
	Model   string   `json:"model"`
	Why     string   `json:"why"`
}

// Run is one fan-out: ~/.baton/fanout/<id>/.
type Run struct {
	Dir, ID string
	Goal    string `json:"goal"`
	Repo    string `json:"repo"`
	Base    string `json:"base"`
	Created int64  `json:"created"`
	Tasks   []Task
}

// State is a worker's task-<id>.json (one file per worker, so wrappers never race).
type State struct {
	Status    string `json:"status"`
	Mode      string `json:"mode,omitempty"`
	Pid       int    `json:"pid,omitempty"`
	ChildPid  int    `json:"childPid,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	StartedAt int64  `json:"startedAt,omitempty"`
	EndedAt   int64  `json:"endedAt,omitempty"`
	Exit      *int   `json:"exit,omitempty"`
	Note      string `json:"note,omitempty"`
}

// Active states: the worker is (or should be) running.
var Active = map[string]bool{"starting": true, "working": true, "in terminal": true}

func runsDir(p paths.Paths) string { return filepath.Join(p.BatonHome, "fanout") }

// FindRun returns the run folder for id, or the newest run when id is empty.
func FindRun(p paths.Paths, id string) (string, error) {
	if id != "" {
		d := filepath.Join(runsDir(p), id)
		if !fsx.Exists(filepath.Join(d, "run.json")) {
			return "", fmt.Errorf("no fan-out run '%s'", id)
		}
		return d, nil
	}
	runs := listRuns(p)
	if len(runs) == 0 {
		return "", errors.New("no fan-out runs yet. Start one with /fanout <task> inside Claude")
	}
	return filepath.Join(runsDir(p), runs[len(runs)-1]), nil
}

func listRuns(p paths.Paths) []string {
	entries, _ := os.ReadDir(runsDir(p))
	var out []string
	for _, e := range entries {
		if fsx.Exists(filepath.Join(runsDir(p), e.Name(), "run.json")) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out) // ids start with the date
	return out
}

// LoadRun reads run.json and plan.json.
func LoadRun(dir string) (*Run, error) {
	r := &Run{Dir: dir, ID: filepath.Base(dir)}
	b, err := fsx.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, r); err != nil {
		return nil, err
	}
	var plan struct {
		Tasks []Task `json:"tasks"`
	}
	if b, err := fsx.ReadFile(filepath.Join(dir, "plan.json")); err == nil {
		json.Unmarshal(b, &plan)
	}
	r.Tasks = plan.Tasks
	return r, nil
}

// Task returns the task with id.
func (r *Run) Task(id string) (Task, bool) {
	for _, t := range r.Tasks {
		if string(t.ID) == id {
			return t, true
		}
	}
	return Task{}, false
}

func (r *Run) stateFile(id ID) string { return filepath.Join(r.Dir, fmt.Sprintf("task-%s.json", id)) }

// State reads a worker's state ("planned" when none yet).
func (r *Run) State(id ID) State {
	s := State{Status: "planned"}
	if b, err := fsx.ReadFile(r.stateFile(id)); err == nil {
		json.Unmarshal(b, &s)
	}
	return s
}

// SetState applies change to the worker's current state and saves it.
func (r *Run) SetState(id ID, change func(*State)) State {
	s := r.State(id)
	change(&s)
	if b, err := json.MarshalIndent(s, "", "  "); err == nil {
		fsx.WriteAtomic(r.stateFile(id), b)
	}
	return s
}

// Worktree, Branch and MergeBranch: fan/<run>/w<id> and fan/<run>/all (git can't have fan/<run> and
// fan/<run>/x both).
func (r *Run) Worktree(id ID) string   { return filepath.Join(r.Dir, "wt", string(id)) }
func (r *Run) Branch(id ID) string     { return fmt.Sprintf("fan/%s/w%s", r.ID, id) }
func (r *Run) MergeBranch() string     { return fmt.Sprintf("fan/%s/all", r.ID) }
func (r *Run) MergeWorktree() string   { return filepath.Join(r.Dir, "wt", "_merge") }
func (r *Run) ResultFile(id ID) string { return filepath.Join(r.Worktree(id), ".fanout", "result.md") }
func (r *Run) LogFile(id ID) string    { return filepath.Join(r.Dir, "logs", string(id)+".log") }
func account(p paths.Paths, name string) (accounts.Account, bool) {
	list, _ := accounts.Load(p)
	for _, a := range list {
		if a.Name == name {
			return a, true
		}
	}
	return accounts.Account{}, false
}

// git runs git in dir: trimmed-at-the-end output (leading spaces matter for porcelain).
func git(dir string, args ...string) (string, error) {
	cmd := gitCommand(dir, args...)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		return strings.TrimRight(out.String(), "\r\n "), fmt.Errorf("%s", strings.TrimSpace(errb.String()))
	}
	return strings.TrimRight(out.String(), "\r\n "), nil
}

func gitCommand(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	hideWindow(cmd)
	return cmd
}

var reSlug = regexp.MustCompile(`[^a-z0-9]+`)

// New creates a run for the git repository containing cwd. Returns the run and notes for the lead.
func New(p paths.Paths, goal, cwd string) (*Run, []string, error) {
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return nil, nil, errors.New("usage: baton fan new <goal>")
	}
	repo, err := git(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, nil, errors.New("fan-out needs a git repository: run it inside one")
	}
	base, err := git(repo, "rev-parse", "HEAD")
	if err != nil {
		return nil, nil, errors.New("the repository has no commits yet: commit once first")
	}
	var words []string
	for _, w := range strings.Split(reSlug.ReplaceAllString(strings.ToLower(goal), "-"), "-") {
		if w != "" && len(words) < 4 {
			words = append(words, w)
		}
	}
	slug := strings.Join(words, "-")
	if slug == "" {
		slug = "task"
	}
	id := time.Now().Format("060102-1504") + "-" + slug
	for fsx.Exists(filepath.Join(runsDir(p), id)) {
		id += "x"
	}
	dir := filepath.Join(runsDir(p), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	abs, _ := filepath.Abs(filepath.FromSlash(repo))
	r := &Run{Dir: dir, ID: id, Goal: goal, Repo: abs, Base: base, Created: time.Now().UnixMilli()}
	b, _ := json.MarshalIndent(map[string]any{"goal": goal, "repo": abs, "base": base, "created": r.Created}, "", "  ")
	if err := fsx.WriteAtomic(filepath.Join(dir, "run.json"), b); err != nil {
		return nil, nil, err
	}
	var notes []string
	if dirty, _ := git(repo, "status", "--porcelain"); dirty != "" {
		notes = append(notes, "Note: the repo has uncommitted changes; workers start from the last commit and will not see them.")
	}
	return r, notes, nil
}
