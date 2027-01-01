package doctor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/share"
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

func TestChatRetentionWarning(t *testing.T) {
	type extraAccount struct {
		name         string
		agent        string
		separate     bool
		realProjects bool
		linkProjects bool
		settingsDir  bool   // create settings.json as a directory (unreadable)
		settings     string // empty means do not create settings.json
	}
	cases := []struct {
		name           string
		mainSettings   string // empty means do not create settings.json
		extras         []extraAccount
		wantWarn       bool
		wantDetailSubs []string
		wantFixSubs    []string
		forbidInReport []string
	}{
		{
			name:         "shorter than explicit main",
			mainSettings: `{"cleanupPeriodDays":90,"theme":"dark"}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", settings: `{"cleanupPeriodDays":7,"apiKeyHelper":"SECRET_HELPER"}`},
			},
			wantWarn:       true,
			wantDetailSubs: []string{"work", "7", "90", "projects/"},
			wantFixSubs:    []string{"90", "baton accounts separate work on"},
			forbidInReport: []string{"SECRET_HELPER", "apiKeyHelper"},
		},
		{
			name:         "shorter than default main 30",
			mainSettings: `{"theme":"dark"}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", settings: `{"cleanupPeriodDays":14}`},
			},
			wantWarn:       true,
			wantDetailSubs: []string{"work", "14", "30 (default)"},
			wantFixSubs:    []string{"30"},
		},
		{
			name:         "positive whole days and BOM with missing main settings",
			mainSettings: "",
			extras: []extraAccount{
				{name: "work", agent: "claude", settings: "\xEF\xBB\xBF" + `{"cleanupPeriodDays":5}`},
			},
			wantWarn:       true,
			wantDetailSubs: []string{"work", "5", "30 (default)"},
		},
		{
			name:         "equal to main does not warn",
			mainSettings: `{"cleanupPeriodDays":30}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", settings: `{"cleanupPeriodDays":30}`},
			},
			wantWarn: false,
		},
		{
			name:         "higher than main does not warn",
			mainSettings: `{"cleanupPeriodDays":14}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", settings: `{"cleanupPeriodDays":60}`},
			},
			wantWarn: false,
		},
		{
			name:         "unset on extra account does not warn",
			mainSettings: `{"cleanupPeriodDays":90}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", settings: `{"theme":"light"}`},
			},
			wantWarn: false,
		},
		{
			name:         "missing extra settings file does not warn",
			mainSettings: `{"cleanupPeriodDays":90}`,
			extras: []extraAccount{
				{name: "work", agent: "claude"},
			},
			wantWarn: false,
		},
		{
			name:         "malformed extra settings json handled conservatively",
			mainSettings: `{"cleanupPeriodDays":90}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", settings: `{broken SECRET_RAW_CONFIG`},
			},
			wantWarn:       false,
			forbidInReport: []string{"SECRET_RAW_CONFIG"},
		},
		{
			name:         "malformed main settings json handled conservatively",
			mainSettings: `{broken MAIN_SECRET_RAW`,
			extras: []extraAccount{
				{name: "work", agent: "claude", settings: `{"cleanupPeriodDays":7}`},
			},
			wantWarn:       false,
			forbidInReport: []string{"MAIN_SECRET_RAW"},
		},
		{
			name:         "non-numeric null and negative values handled conservatively",
			mainSettings: `{"cleanupPeriodDays":30}`,
			extras: []extraAccount{
				{name: "str", agent: "claude", settings: `{"cleanupPeriodDays":"7"}`},
				{name: "nilv", agent: "claude", settings: `{"cleanupPeriodDays":null}`},
				{name: "neg", agent: "claude", settings: `{"cleanupPeriodDays":-1}`},
				{name: "zero", agent: "claude", settings: `{"cleanupPeriodDays":0}`},
				{name: "fraction", agent: "claude", settings: `{"cleanupPeriodDays":1.5}`},
				{name: "boolv", agent: "claude", settings: `{"cleanupPeriodDays":false}`},
			},
			wantWarn: false,
		},
		{
			name:         "separate claude account does not warn",
			mainSettings: `{"cleanupPeriodDays":90}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", separate: true, settings: `{"cleanupPeriodDays":7}`},
			},
			wantWarn: false,
		},
		{
			name:         "unlinked real projects folder does not warn",
			mainSettings: `{"cleanupPeriodDays":90}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", realProjects: true, settings: `{"cleanupPeriodDays":7}`},
			},
			wantWarn: false,
		},
		{
			name:         "non-claude account ignored",
			mainSettings: `{"cleanupPeriodDays":90}`,
			extras: []extraAccount{
				{name: "cx", agent: "codex", settings: `{"cleanupPeriodDays":1}`},
			},
			wantWarn: false,
		},
		{
			name:         "linked projects folder warns",
			mainSettings: `{"cleanupPeriodDays":60}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", linkProjects: true, settings: `{"cleanupPeriodDays":10}`},
			},
			wantWarn:       true,
			wantDetailSubs: []string{"work", "10", "60"},
		},
		{
			name:         "non-numeric main cleanupPeriodDays handled conservatively",
			mainSettings: `{"cleanupPeriodDays":"ninety"}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", settings: `{"cleanupPeriodDays":7}`},
			},
			wantWarn: false,
		},
		{
			name:         "unreadable extra settings handled conservatively",
			mainSettings: `{"cleanupPeriodDays":90}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", settingsDir: true},
			},
			wantWarn: false,
		},
		{
			name:         "multiple shorter accounts listed in order",
			mainSettings: `{"cleanupPeriodDays":90}`,
			extras: []extraAccount{
				{name: "work", agent: "claude", settings: `{"cleanupPeriodDays":7}`},
				{name: "personal", agent: "claude", settings: `{"cleanupPeriodDays":14}`},
			},
			wantWarn:       true,
			wantDetailSubs: []string{"work (7), personal (14)", "90"},
			wantFixSubs:    []string{"baton accounts separate <name> on"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, o := setup(t)
			if tc.mainSettings != "" {
				if err := os.MkdirAll(p.ClaudeMain, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(p.ClaudeMain, "settings.json"), []byte(tc.mainSettings), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			list := []accounts.Account{{Name: "main", Agent: "claude"}}
			for _, ex := range tc.extras {
				dir := filepath.Join(p.UserHome, ".claude-"+ex.name)
				if ex.agent != "claude" {
					dir = filepath.Join(p.UserHome, "."+ex.agent+"-"+ex.name)
				}
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if ex.realProjects {
					if err := os.MkdirAll(filepath.Join(dir, "projects"), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				if ex.linkProjects {
					if _, err := share.Sync(p, dir); err != nil {
						t.Fatal(err)
					}
				}
				if ex.settingsDir {
					if err := os.MkdirAll(filepath.Join(dir, "settings.json"), 0o755); err != nil {
						t.Fatal(err)
					}
				} else if ex.settings != "" {
					if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(ex.settings), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				list = append(list, accounts.Account{Name: ex.name, Dir: dir, Agent: ex.agent, Separate: ex.separate})
			}
			if err := accounts.Save(p, list); err != nil {
				t.Fatal(err)
			}

			checks := Run(p, o)
			var found *Check
			for i := range checks {
				if checks[i].Name == "Chat retention" {
					found = &checks[i]
					break
				}
			}
			if tc.wantWarn {
				if found == nil || found.Status != Warn {
					t.Fatalf("expected Chat retention warning, got %+v (all: %+v)", found, checks)
				}
				if NeedsInstall([]Check{*found}) || Failed([]Check{*found}) {
					t.Fatal("a retention warning should never trigger installation or a failure")
				}
				for _, sub := range tc.wantDetailSubs {
					if !strings.Contains(found.Detail, sub) {
						t.Errorf("detail %q missing %q", found.Detail, sub)
					}
				}
				for _, sub := range tc.wantFixSubs {
					if !strings.Contains(found.Fix, sub) {
						t.Errorf("fix %q missing %q", found.Fix, sub)
					}
				}
				if found.Fix == fixInstall {
					t.Error("chat retention warning must not trigger baton install --fix")
				}
			} else if found != nil {
				t.Fatalf("unexpected Chat retention check: %+v", *found)
			}
			for _, c := range checks {
				for _, secret := range tc.forbidInReport {
					if strings.Contains(c.Detail, secret) || strings.Contains(c.Fix, secret) {
						t.Errorf("check %q leaked %q", c.Name, secret)
					}
				}
			}
		})
	}
}
