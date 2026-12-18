package doctor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/shell"
)

func setup(t *testing.T) (paths.Paths, shell.Options) {
	uh := t.TempDir()
	t.Setenv("BATON_USER_HOME", uh)
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	o := shell.DefaultOptions(p)
	o.Exe = filepath.Join(p.BatonHome, "bin", "baton.exe")
	lookPath = func(name string) (string, error) {
		if name == "claude" || name == "git" {
			return "/bin/" + name, nil
		}
		return "", exec.ErrNotFound
	}
	t.Cleanup(func() { lookPath = exec.LookPath })
	return p, o
}

func find(checks []Check, name string) Check {
	for _, c := range checks {
		if strings.HasPrefix(c.Name, name) {
			return c
		}
	}
	return Check{Status: Fail, Detail: "no check named " + name} // a missing check must not pass as OK
}

func TestFreshMachineNeedsInstall(t *testing.T) {
	p, o := setup(t)
	checks := Run(p, o)
	for _, n := range []string{"Shell profile", "Status line", "Slash commands"} {
		if c := find(checks, n); c.Status != Fail || !strings.Contains(c.Fix, "baton install") {
			t.Fatalf("%s: %+v", n, c)
		}
	}
	if !Failed(checks) {
		t.Fatal("fresh machine should report failures")
	}
	if c := find(checks, "Usage reminder"); c.Status != Warn || !NeedsInstall(checks) {
		t.Fatalf("missing usage reminder should be a warning that --fix repairs: %+v", c)
	}
}

func TestHealthyAfterInstall(t *testing.T) {
	p, o := setup(t)
	if _, err := shell.Install(p, o); err != nil {
		t.Fatal(err)
	}
	checks := Run(p, o)
	for _, n := range []string{"Shell profile", "Status line", "Usage reminder", "Project memory", "Slash commands", "Setup skill", "Accounts", "Claude Code", "git"} {
		if c := find(checks, n); c.Status != OK {
			t.Fatalf("%s: %+v", n, c)
		}
	}
}

func TestAccountProblems(t *testing.T) {
	p, o := setup(t)
	shell.Install(p, o)
	work := filepath.Join(p.UserHome, ".claude-work")
	os.MkdirAll(work, 0o755)
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "work", Dir: work, Agent: "claude"}, {Name: "cx", Dir: filepath.Join(p.UserHome, ".codex"), Agent: "codex"}})
	checks := Run(p, o)
	if c := find(checks, "Account work"); c.Status != Warn || !strings.Contains(c.Detail, "not logged in") {
		t.Fatalf("work: %+v", c)
	}
	if c := find(checks, "Account cx"); c.Status != Fail || !strings.Contains(c.Detail, "codex is not installed") {
		t.Fatalf("cx: %+v", c)
	}
}

func TestOldVersionLeftovers(t *testing.T) {
	p, o := setup(t)
	shell.Install(p, o)
	f := o.PowerShellProfiles
	if len(f) == 0 {
		f = o.RCFiles
	}
	b, _ := os.ReadFile(f[0])
	os.WriteFile(f[0], append(b, []byte("\n. \"$HOME"+`\.baton\shell.ps1`+"\"\nbaton() { bash \"$HOME/.baton/baton.sh\"; }\n")...), 0o644)
	if c := find(Run(p, o), "Shell profile"); c.Status != Fail || !strings.Contains(c.Detail, "old version") {
		t.Fatalf("%+v", c)
	}
}

func TestHooksMustSitUnderTheirEvent(t *testing.T) {
	p, o := setup(t)
	shell.Install(p, o)
	f := filepath.Join(p.ClaudeMain, "settings.json")
	b, _ := os.ReadFile(f)
	moved := strings.Replace(string(b), `"SessionStart"`, `"PreToolUse"`, 1) // right command, wrong event
	os.WriteFile(f, []byte(moved), 0o644)
	if c := find(Run(p, o), "Project memory"); c.Status != Warn {
		t.Fatalf("hook under the wrong event should warn: %+v", c)
	}
}

func TestJSONRows(t *testing.T) {
	checks := []Check{{OK, "a", "ready", ""}, {Warn, "b", "partial", "hint"}, {Fail, "c", "missing", "repair"}}
	rows := JSONRows(checks)
	if len(rows) != len(checks) {
		t.Fatalf("got %d rows", len(rows))
	}
	for i, status := range []string{"ok", "warn", "fail"} {
		if r := rows[i]; r.Name != checks[i].Name || r.Detail != checks[i].Detail || r.Status != status {
			t.Fatalf("row %d: %+v", i, r)
		}
	}
	if JSONRows(nil) == nil {
		t.Fatal("empty report must encode as []")
	}
}
