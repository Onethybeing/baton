package fanout

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/notify"
	"github.com/Onethybeing/baton/internal/paths"
)

// TestMain builds the baton binary once: workers run as `baton fan run ...` processes.
func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "batonbin")
	exe := filepath.Join(dir, "baton")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", exe, "../../cmd/baton").CombinedOutput(); err != nil {
		fmt.Println("build failed:", string(out))
		os.Exit(1)
	}
	SelfExe = exe
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

const fakeJS = `const fs = require('fs'), [agent, ...args] = process.argv.slice(2);
const task = (process.env.BATON_FANOUT || '/?').split('/')[1];
const home = process.env.CLAUDE_CONFIG_DIR || process.env.CODEX_HOME || process.env.COPILOT_HOME || process.env.GEMINI_CLI_HOME || process.env.XDG_DATA_HOME || '(default)';
fs.appendFileSync('.fanout/fake-args.txt', agent + ' home=' + home.split(/[\\/]/).pop() + ' cfg=' + (process.env.CLAUDE_CONFIG_DIR ? 'set' : 'unset') + ' args=' + args.join(' | ') + '\n');
if (agent === 'gemini' && process.env.FAKE_UNTRUSTED) process.exit(55); // Gemini's untrusted-folder exit
console.log(JSON.stringify({ type: 'assistant', message: { content: [{ type: 'tool_use', name: 'Write', input: { file_path: agent + '-' + task + '.txt' } }] } }));
const card = fs.readFileSync('.fanout/card.md', 'utf8');
if (/FAIL/.test(card)) { console.log(JSON.stringify({ type: 'error', message: 'model not supported for this account' })); process.exit(1); }
setTimeout(() => {
  fs.writeFileSync(agent + '-' + task + '.txt', 'work\n');
  if (/CONFLICT/.test(card)) fs.writeFileSync('shared.txt', 'from ' + task + '\n');
  fs.writeFileSync('.fanout/result.md', 'Worker ' + task + ' (' + agent + ') wrote ' + agent + '-' + task + '.txt.');
  console.log(JSON.stringify({ type: 'result', subtype: 'success' }));
}, /SLOW/.test(card) ? 6000 : 1500);
`

type env struct {
	p    paths.Paths
	repo string
	run  *Run
}

func setup(t *testing.T, plan string, cards map[string]string) env {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	t.Setenv("BATON_HOME", p.BatonHome)
	t.Setenv("BATON_USER_HOME", uh)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "") // host values must not leak into the stand-in agents
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	bin := filepath.Join(uh, "fakebin")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "fake.js"), []byte(fakeJS), 0o644)
	for _, a := range []string{"claude", "codex", "copilot", "gemini", "opencode"} {
		if runtime.GOOS == "windows" {
			os.WriteFile(filepath.Join(bin, a+".cmd"), []byte(fmt.Sprintf("@ECHO off\r\nSET dp0=%%~dp0\r\n\"%%_prog%%\"  \"%%dp0%%\\fake.js\" %s %%*\r\n", a)), 0o644)
			// the shim passes the agent name as the first argument: rewrite to a per-agent script
			os.WriteFile(filepath.Join(bin, a+".js"), []byte("process.argv.splice(2, 0, '"+a+"'); require('./fake.js');"), 0o644)
			os.WriteFile(filepath.Join(bin, a+".cmd"), []byte("@ECHO off\r\nSET dp0=%~dp0\r\n\"%_prog%\"  \"%dp0%\\"+a+".js\" %*\r\n"), 0o644)
		} else {
			os.WriteFile(filepath.Join(bin, a), []byte("#!/bin/sh\nexec \""+node+"\" \""+filepath.Join(bin, "fake.js")+"\" "+a+" \"$@\"\n"), 0o755)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	os.MkdirAll(filepath.Join(uh, ".codex"), 0o755)
	accounts.Save(p, []accounts.Account{
		{Name: "main", Agent: "claude"},
		{Name: "cx", Dir: filepath.Join(uh, ".codex"), Agent: "codex"},
		{Name: "cp", Dir: filepath.Join(uh, ".copilot"), Agent: "copilot"},
		{Name: "gm", Dir: filepath.Join(uh, ".gemini-gm", ".gemini"), Agent: "gemini"},
		{Name: "oc", Dir: filepath.Join(uh, ".opencode-oc", "opencode"), Agent: "opencode"},
	})
	repo := filepath.Join(uh, "proj")
	os.MkdirAll(repo, 0o755)
	g := func(a ...string) {
		c := exec.Command("git", a...)
		c.Dir = repo
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", a, out)
		}
	}
	g("init", "-q")
	g("config", "user.name", "t")
	g("config", "user.email", "t@t")
	g("config", "core.autocrlf", "false")
	os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("base\n"), 0o644)
	g("add", ".")
	g("commit", "-qm", "init")
	r, _, err := New(p, "add three parts", repo)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(r.Dir, "plan.json"), []byte(plan), 0o644)
	os.WriteFile(filepath.Join(r.Dir, "brief.md"), []byte("Shared brief."), 0o644)
	for id, c := range cards {
		os.WriteFile(filepath.Join(r.Dir, "card-"+id+".md"), []byte(c), 0o644)
	}
	r, _ = LoadRun(r.Dir)
	return env{p, repo, r}
}

const plan3 = `{"tasks":[{"id":1,"title":"Part one","owns":["one/**"],"account":"main","model":"opus","why":"hard"},
 {"id":2,"title":"Part two","owns":["two/**"],"account":"cx","why":"mechanical"},
 {"id":3,"title":"Slow part","owns":["three/**"],"account":"cp","why":"simple"}]}`

func TestPlanChecks(t *testing.T) {
	e := setup(t, `{"tasks":[{"id":1,"title":"A","owns":["src/**"],"account":"nobody"},{"id":1,"title":"","owns":["src/a.go"],"account":"main"}]}`,
		map[string]string{"1": "card"})
	errs, warns := CheckPlan(e.p, e.run)
	all := strings.Join(errs, "\n")
	for _, want := range []string{"account 'nobody' does not exist", "Task id 1 is used twice", "Task 1 has no title"} {
		if !strings.Contains(all, want) {
			t.Fatalf("missing %q in %v", want, errs)
		}
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "may touch the same files") {
		t.Fatalf("warns %v", warns)
	}
	var out bytes.Buffer
	if PrintPlan(e.p, e.run, &out) {
		t.Fatal("PrintPlan should report errors")
	}
}

func status(t *testing.T, e env) string {
	var out bytes.Buffer
	Status(e.p, e.run, &out)
	return out.String()
}

func TestBackgroundRunEndToEnd(t *testing.T) {
	e := setup(t, plan3, map[string]string{"1": "Task 1 CONFLICT", "2": "Task 2 CONFLICT", "3": "Task 3 SLOW"})
	var out bytes.Buffer
	if err := Start(e.p, e.run, "bg", false, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	// the starting call has returned; the detached workers keep running
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(status(t, e), "#3 ● working") {
		time.Sleep(200 * time.Millisecond)
	}
	if s := status(t, e); !strings.Contains(s, "#3 ● working") {
		t.Fatalf("slow worker not running:\n%s", s)
	}
	Wait(e.p, e.run, 2*time.Minute, &bytes.Buffer{})
	s := status(t, e)
	if strings.Count(s, "✔ done") != 3 || !strings.Contains(s, "files:2") {
		t.Fatalf("after wait:\n%s", s)
	}
	args := func(id string) string {
		b, _ := os.ReadFile(filepath.Join(e.run.Worktree(ID(id)), ".fanout", "fake-args.txt"))
		return string(b)
	}
	if a := args("1"); !strings.Contains(a, "claude home=(default) cfg=unset args=-p | Read .fanout/WORKER.md and follow it. | --session-id |") ||
		!strings.Contains(a, "--permission-mode | acceptEdits | --allowedTools | Bash | --model | opus") {
		t.Fatalf("claude args: %s", a)
	}
	if a := args("2"); !strings.HasPrefix(a, "codex home=.codex cfg=unset args=exec | --json | -s | workspace-write | Read .fanout/WORKER.md") {
		t.Fatalf("codex args: %s", a)
	}
	if a := args("3"); !strings.HasPrefix(a, "copilot home=.copilot cfg=unset args=-p | Read .fanout/WORKER.md and follow it. | --allow-all-tools | --no-ask-user | --output-format | json") {
		t.Fatalf("copilot args: %s", a)
	}
	if acts := LastActions(e.run, "1", 5); len(acts) == 0 || !strings.Contains(strings.Join(acts, "|"), "Write claude-1.txt") {
		t.Fatalf("log parsing: %q", acts)
	}
	out.Reset()
	if err := Collect(e.p, e.run, &out); err != nil {
		t.Fatal(err)
	}
	c := reANSI.ReplaceAllString(out.String(), "")
	if !strings.Contains(c, "## #1 Part one — done, merged") || !strings.Contains(c, "## #2 Part two — done, CONFLICT in shared.txt") ||
		!strings.Contains(c, "## #3 Slow part — done, merged") || !strings.Contains(c, "Worker 3 (copilot) wrote copilot-3.txt.") {
		t.Fatalf("collect:\n%s", c)
	}
	merged, _ := git(e.run.MergeWorktree(), "log", "--oneline")
	if strings.Count(merged, "Merge fan-out worker") != 2 {
		t.Fatalf("merge log:\n%s", merged)
	}
	out.Reset()
	Cleanup(e.p, e.run, &out)
	branches, _ := git(e.repo, "branch", "--list", "fan/*")
	if !strings.Contains(branches, e.run.MergeBranch()) || !strings.Contains(branches, e.run.Branch("2")) || strings.Contains(branches, e.run.Branch("1")) {
		t.Fatalf("branches after cleanup:\n%s\n%s", branches, out.String())
	}
}

func TestFailedWorkerShowsLastLogLine(t *testing.T) {
	e := setup(t, `{"tasks":[{"id":1,"title":"Fails","owns":["x/**"],"account":"cx"}]}`, map[string]string{"1": "FAIL"})
	notes := filepath.Join(t.TempDir(), "notes.log")
	t.Setenv("BATON_NOTIFY_LOG", notes) // inherited by the detached worker
	notify.SetEnabled(e.p, true)
	if err := Start(e.p, e.run, "bg", false, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	Wait(e.p, e.run, time.Minute, &bytes.Buffer{})
	if s := status(t, e); !strings.Contains(s, "✖ failed") || !strings.Contains(s, "last log: model not supported for this account") {
		t.Fatalf("status:\n%s", s)
	}
	if b, _ := os.ReadFile(notes); !strings.Contains(string(b), "Fails") || !strings.Contains(string(b), "failed") {
		t.Fatalf("no failure notification: %q", b)
	}
}

func TestStartTwiceRefused(t *testing.T) {
	e := setup(t, `{"tasks":[{"id":1,"title":"A","owns":["x/**"],"account":"main"}]}`, map[string]string{"1": "card"})
	Start(e.p, e.run, "bg", false, &bytes.Buffer{})
	if err := Start(e.p, e.run, "bg", false, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "already started") {
		t.Fatalf("got %v", err)
	}
	Wait(e.p, e.run, time.Minute, &bytes.Buffer{})
}

func TestOpenTerminalsDry(t *testing.T) {
	e := setup(t, plan3, map[string]string{"1": "a", "2": "b", "3": "c"})
	t.Setenv("BATON_FANOUT_DRY", "1")
	msg := OpenTerminals(e.run, []ID{"1", "2", "3"}, true, false)
	if runtime.GOOS == "windows" {
		if !strings.Contains(msg, "DRY wt -w 0 new-tab --title") || strings.Count(msg, "split-pane") != 3 || !strings.Contains(msg, "fan run "+e.run.ID+" 3 -i") {
			t.Fatalf("got %s", msg)
		}
	}
}

func TestMoveToTerminalClearsPid(t *testing.T) {
	e := setup(t, `{"tasks":[{"id":1,"title":"Slow","owns":["x/**"],"account":"main"}]}`, map[string]string{"1": "SLOW"})
	t.Setenv("BATON_FANOUT_DRY", "1")
	Start(e.p, e.run, "bg", false, &bytes.Buffer{})
	time.Sleep(2 * time.Second)
	MoveToTerminal(e.run, "1")
	s := e.run.State("1")
	if s.Status != "in terminal" || s.Pid != 0 {
		t.Fatalf("state %+v", s)
	}
	if st := LiveState(e.run, "1"); st.Status != "in terminal" {
		t.Fatalf("live state %+v (killed background pid read as a crash)", st)
	}
	b, _ := json.Marshal(s)
	_ = b
}

// A Claude worker can only be resumed when a chat id was recorded; otherwise it starts its chat.
func TestShouldResume(t *testing.T) {
	cases := []struct {
		agent, saved string
		resume, want bool
	}{
		{"claude", "", true, false}, // pressed t before the worker recorded a chat
		{"claude", "abc", true, true},
		{"codex", "", true, true}, // codex/copilot ids are looked up from their logs
		{"claude", "abc", false, false},
	}
	for _, c := range cases {
		if got := shouldResume(c.agent, c.saved, c.resume); got != c.want {
			t.Errorf("shouldResume(%q, %q, %v) = %v, want %v", c.agent, c.saved, c.resume, got, c.want)
		}
	}
}

func TestOpenTerminalsEscapesSemicolons(t *testing.T) {
	e := setup(t, `{"tasks":[{"id":1,"title":"Auth; tests","owns":["a/**"],"account":"main"},{"id":2,"title":"B","owns":["b/**"],"account":"main"}]}`, map[string]string{"1": "a", "2": "b"})
	t.Setenv("BATON_FANOUT_DRY", "1")
	msg := OpenTerminals(e.run, []ID{"1", "2"}, true, false)
	if runtime.GOOS == "windows" && (!strings.Contains(msg, `Auth\; tests`) || strings.Count(msg, ` ";" `) != 2) {
		t.Fatalf("got %s", msg)
	}
}

func TestStartErrorIsNotAnExit(t *testing.T) {
	if !isStartError(exec.Command("definitely-not-a-baton-tool-xyz").Run()) {
		t.Fatal("a tool that cannot start must be reported as failed")
	}
	if isStartError(exec.Command("git", "--no-such-flag").Run()) || isStartError(nil) {
		t.Fatal("an exit with a code is not a start error")
	}
}

func TestWorkerThatCannotStartNotifies(t *testing.T) {
	e := setup(t, `{"tasks":[{"id":1,"title":"Ghost","owns":["x/**"],"account":"nobody"}]}`, map[string]string{"1": "c"})
	notes := filepath.Join(t.TempDir(), "notes.log")
	t.Setenv("BATON_NOTIFY_LOG", notes)
	notify.SetEnabled(e.p, true)
	os.MkdirAll(e.run.Worktree("1"), 0o755)
	if err := RunWorker(e.p, e.run.ID, "1", false, false, &bytes.Buffer{}); err == nil {
		t.Fatal("expected an error for a missing account")
	}
	if b, _ := os.ReadFile(notes); !strings.Contains(string(b), "Ghost") || !strings.Contains(string(b), "failed") {
		t.Fatalf("no notification: %q", b)
	}
}

func TestGeminiWorker(t *testing.T) {
	e := setup(t, `{"tasks":[{"id":1,"title":"G","owns":["g/**"],"account":"gm","model":"flash"}]}`, map[string]string{"1": "task"})
	if err := Start(e.p, e.run, "bg", false, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	Wait(e.p, e.run, time.Minute, &bytes.Buffer{})
	b, _ := os.ReadFile(filepath.Join(e.run.Worktree("1"), ".fanout", "fake-args.txt"))
	if !strings.HasPrefix(string(b), "gemini home=.gemini-gm cfg=unset args=-m | flash | -p | Read .fanout/WORKER.md and follow it. | --approval-mode=yolo | --output-format | stream-json") {
		t.Fatalf("gemini worker args: %s", b)
	}
}

func TestOpenCodeWorker(t *testing.T) {
	e := setup(t, `{"tasks":[{"id":1,"title":"O","owns":["o/**"],"account":"oc","model":"opencode/m1"}]}`, map[string]string{"1": "task"})
	if err := Start(e.p, e.run, "bg", false, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	Wait(e.p, e.run, time.Minute, &bytes.Buffer{})
	b, _ := os.ReadFile(filepath.Join(e.run.Worktree("1"), ".fanout", "fake-args.txt"))
	if !strings.HasPrefix(string(b), "opencode home=.opencode-oc cfg=unset args=run | --auto | --format | json | -m | opencode/m1 | --standalone | Read .fanout/WORKER.md and follow it.") {
		t.Fatalf("opencode worker args: %s", b)
	}
}

func TestGeminiUntrustedFolderNote(t *testing.T) {
	t.Setenv("FAKE_UNTRUSTED", "1")
	e := setup(t, `{"tasks":[{"id":1,"title":"G","owns":["g/**"],"account":"gm"}]}`, map[string]string{"1": "task"})
	if err := Start(e.p, e.run, "bg", false, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	Wait(e.p, e.run, time.Minute, &bytes.Buffer{})
	st := e.run.State("1")
	if st.Status != "failed" || !strings.Contains(st.Note, "trust") || !strings.Contains(st.Note, "fanout") {
		t.Fatalf("want a trust hint, got %+v", st)
	}
}

func TestClaudeWorkerSkipsAccountDialog(t *testing.T) {
	// Claude Code 2.1.341+: `claude -p` stops before continuing another account's chat unless told not to.
	e := setup(t, `{"tasks":[{"id":1,"title":"C","owns":["c/**"],"account":"main"}]}`, map[string]string{"1": "task"})
	cmd, _, err := WorkerCommand(e.p, e.run, e.run.Tasks[0], false, true, "sid-1")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cmd.Env, "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1") {
		t.Fatal("claude worker env lacks CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1")
	}
}
