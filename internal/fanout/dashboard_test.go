package fanout

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/paths"
)

func dashRun(t *testing.T) (paths.Paths, *Run) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "cx", Dir: "X", Agent: "codex"}})
	dir := filepath.Join(p.BatonHome, "fanout", "261203-1200-demo")
	os.MkdirAll(filepath.Join(dir, "logs"), 0o755)
	os.WriteFile(filepath.Join(dir, "run.json"), []byte(`{"goal":"add auth","repo":"`+filepath.ToSlash(uh)+`","base":"abc"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "plan.json"), []byte(`{"tasks":[{"id":1,"title":"Login API","account":"main"},{"id":2,"title":"Tests","account":"cx"}]}`), 0o644)
	os.WriteFile(filepath.Join(dir, "logs", "1.log"), []byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"src/auth.ts"}}]}}`+"\n"), 0o644)
	r, _ := LoadRun(dir)
	r.SetState("1", func(s *State) { s.Status, s.StartedAt = "done", time.Now().UnixMilli() })
	r.SetState("2", func(s *State) { s.Status, s.StartedAt = "stopped", time.Now().UnixMilli() })
	os.MkdirAll(r.Worktree("2"), 0o755)
	return p, r
}

func keyMsg(s string) tea.KeyMsg {
	switch s {
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func runDash(t *testing.T, p paths.Paths, r *Run, keys ...string) dashModel {
	tm := teatest.NewTestModel(t, newDash(p, r), teatest.WithInitialTermSize(120, 30))
	for _, k := range keys {
		tm.Send(keyMsg(k))
		time.Sleep(50 * time.Millisecond)
	}
	tm.Send(keyMsg("q"))
	return tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(dashModel)
}

func TestDashboardView(t *testing.T) {
	p, r := dashRun(t)
	m := newDash(p, r)
	m.refresh()
	v := reANSI.ReplaceAllString(m.View(), "")
	for _, want := range []string{"baton fan · add auth", "Login API", "claude·main", "✔ done", "Edit src/auth.ts", "■ stopped", "[t] open in terminal", "[k] stop"} {
		if !strings.Contains(v, want) {
			t.Fatalf("view missing %q:\n%s", want, v)
		}
	}
}

func TestDashboardKeys(t *testing.T) {
	p, r := dashRun(t)
	m := runDash(t, p, r, "down", "enter")
	if m.sel != 1 || !m.details {
		t.Fatalf("sel %d details %v", m.sel, m.details)
	}
	m = runDash(t, p, r, "k")
	if !strings.Contains(m.msg, "Press k again to stop worker 1") {
		t.Fatalf("msg %q", m.msg)
	}
	runDash(t, p, r, "k", "k")
	if s := r.State("1"); s.Status != "stopped" {
		t.Fatalf("k twice did not stop: %+v", s)
	}
	t.Setenv("BATON_FANOUT_DRY", "1")
	m = runDash(t, p, r, "down", "t")
	if s := r.State("2"); s.Status != "in terminal" || s.Pid != 0 || !strings.Contains(m.msg, "DRY") {
		t.Fatalf("t: state %+v msg %q", s, m.msg)
	}
	if m = runDash(t, p, r, "m"); m.action != "collect" {
		t.Fatalf("m action %q", m.action)
	}
}
