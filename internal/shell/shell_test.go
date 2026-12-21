package shell

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/paths"
)

func tp(t *testing.T) paths.Paths {
	uh := t.TempDir()
	return paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
}

func TestShellInitPowerShellGolden(t *testing.T) {
	p := tp(t)
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "o-b", Dir: `C:\U\O'B\.claude-o-b`, Agent: "claude"}, {Name: "cx", Dir: "X", Agent: "codex"}})
	got := ShellInit(p, "powershell", `C:\U\O'B\.baton\bin\baton.exe`)
	want := strings.Join([]string{
		`if (-not (($env:PATH -split ';') -contains 'C:\U\O''B\.baton\bin')) { $env:PATH = 'C:\U\O''B\.baton\bin;' + $env:PATH }`,
		`function global:cc { & 'C:\U\O''B\.baton\bin\baton.exe' @args }`,
		`function global:claude-main { $old = $env:CLAUDE_CONFIG_DIR; $od = $env:CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG; try { Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue; $env:CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG = '1'; claude @args } finally { if ($old) { $env:CLAUDE_CONFIG_DIR = $old } else { Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue }; $env:CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG = $od } }`,
		`function global:claude-o-b { $old = $env:CLAUDE_CONFIG_DIR; $od = $env:CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG; try { $env:CLAUDE_CONFIG_DIR = 'C:\U\O''B\.claude-o-b'; $env:CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG = '1'; claude @args } finally { if ($old) { $env:CLAUDE_CONFIG_DIR = $old } else { Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue }; $env:CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG = $od } }`,
		""}, "\n")
	want += mustCompletion(t, "powershell") // the completion itself is checked in completion_test.go
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestShellInitBash(t *testing.T) {
	p := tp(t)
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "work", Dir: "/h/it's/.claude-work", Agent: "claude"}})
	got := ShellInit(p, "bash", "/h/it's/.baton/bin/baton")
	for _, want := range []string{
		`case ":$PATH:" in *':/h/it'\''s/.baton/bin:'*) ;; *) export PATH='/h/it'\''s/.baton/bin':"$PATH" ;; esac`,
		`claude-main() { (unset CLAUDE_CONFIG_DIR; CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1 claude "$@"); }`,
		`claude-work() { CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1 CLAUDE_CONFIG_DIR='/h/it'\''s/.claude-work' claude "$@"; }`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "cc()") {
		t.Fatal("cc must not be defined in bash/zsh: it is the C compiler there")
	}
}

func TestShellInitSkipsBadNames(t *testing.T) {
	p := tp(t)
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "bad;rm -rf", Dir: "X", Agent: "claude"}, {Name: "Upper", Dir: "Y", Agent: "claude"}})
	got := ShellInit(p, "powershell", "baton.exe") + ShellInit(p, "zsh", "baton")
	if strings.Contains(got, "rm -rf") || strings.Contains(got, "claude-Upper") {
		t.Fatalf("unsafe name passed through:\n%s", got)
	}
}

func opts(t *testing.T, p paths.Paths) Options {
	docs := filepath.Join(p.UserHome, "Documents")
	return Options{Exe: filepath.Join(p.BatonHome, "bin", "baton.exe"),
		PowerShellProfiles: []string{filepath.Join(docs, "WindowsPowerShell", "profile.ps1"), filepath.Join(docs, "PowerShell", "profile.ps1")},
		RCFiles:            []string{filepath.Join(p.UserHome, ".bashrc")}}
}

func TestInstallIdempotentAndReplacesOldLine(t *testing.T) {
	p := tp(t)
	o := opts(t, p)
	os.MkdirAll(filepath.Dir(o.PowerShellProfiles[0]), 0o755)
	os.WriteFile(o.PowerShellProfiles[0], []byte("Set-Alias ll ls\r\n. \"$HOME\\.baton\\shell.ps1\"   # baton: Claude account switcher\r\n"), 0o644)
	os.WriteFile(o.RCFiles[0], []byte("alias ll=ls\nbaton() { bash \"$HOME/.baton/baton.sh\" \"$@\"; }   # Claude account switcher\n"), 0o644)
	for i := 0; i < 2; i++ {
		if _, err := Install(p, o); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range append(o.PowerShellProfiles, o.RCFiles...) {
		b, _ := os.ReadFile(f)
		s := string(b)
		if strings.Count(s, "shell-init") != 1 || strings.Contains(s, "shell.ps1") || strings.Contains(s, "baton.sh") {
			t.Fatalf("%s:\n%s", f, s)
		}
		if strings.Contains(f, "profile.ps1") && strings.Contains(f, "WindowsPowerShell") && !strings.Contains(s, "Set-Alias ll ls") {
			t.Fatal("other profile lines lost")
		}
	}
	if b, err := os.ReadFile(filepath.Join(p.ClaudeMain, "skills", "baton-setup", "SKILL.md")); err != nil || !strings.Contains(string(b), "name: baton-setup") {
		t.Fatalf("setup skill not installed: %v", err)
	}
	for _, c := range []string{"usage-all.md", "fanout.md"} {
		b, err := os.ReadFile(filepath.Join(p.ClaudeMain, "commands", c))
		if err != nil || strings.Contains(string(b), "node ") {
			t.Fatalf("%s: %v %q", c, err, b)
		}
	}
}

func readSettings(t *testing.T, p paths.Paths) map[string]any {
	b, _ := os.ReadFile(filepath.Join(p.ClaudeMain, "settings.json"))
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("settings.json invalid: %s", b)
	}
	return m
}

func TestStatusLineKeepsOldAsInner(t *testing.T) {
	p := tp(t)
	os.MkdirAll(p.ClaudeMain, 0o755)
	os.WriteFile(filepath.Join(p.ClaudeMain, "settings.json"), []byte(`{"model": "opus", "statusLine": {"type": "command", "command": "my-status --x", "padding": 1}, "zzz": true}`), 0o644)
	o := opts(t, p)
	Install(p, o)
	Install(p, o)
	sl := readSettings(t, p)["statusLine"].(map[string]any)
	if sl["command"] != StatusLineCommand || sl["padding"] != float64(1) {
		t.Fatalf("statusLine %v", sl)
	}
	if b, _ := os.ReadFile(filepath.Join(p.BatonHome, "statusline-inner.txt")); strings.TrimSpace(string(b)) != "my-status --x" {
		t.Fatalf("inner %q", b)
	}
	bak, _ := os.ReadFile(filepath.Join(p.ClaudeMain, "settings.json.bak"))
	if !strings.Contains(string(bak), "my-status") {
		t.Fatalf("backup is not the original: %s", bak)
	}
	raw, _ := os.ReadFile(filepath.Join(p.ClaudeMain, "settings.json"))
	if strings.Index(string(raw), `"model"`) > strings.Index(string(raw), `"zzz"`) {
		t.Fatal("key order changed")
	}
}

func TestStatusLineMigratesOldNodeCommand(t *testing.T) {
	p := tp(t)
	os.MkdirAll(p.ClaudeMain, 0o755)
	os.MkdirAll(p.BatonHome, 0o755)
	os.WriteFile(filepath.Join(p.BatonHome, "statusline-inner.txt"), []byte("keep-me\n"), 0o644)
	os.WriteFile(filepath.Join(p.ClaudeMain, "settings.json"), []byte(`{"statusLine": {"type": "command", "command": "node C:/Users/x/.baton/statusline.js"}}`), 0o644)
	Install(p, opts(t, p))
	if sl := readSettings(t, p)["statusLine"].(map[string]any); sl["command"] != StatusLineCommand {
		t.Fatalf("not migrated: %v", sl)
	}
	if b, _ := os.ReadFile(filepath.Join(p.BatonHome, "statusline-inner.txt")); string(b) != "keep-me\n" {
		t.Fatalf("inner overwritten: %q", b)
	}
}

func TestStatusLineInvalidSettingsUntouched(t *testing.T) {
	p := tp(t)
	os.MkdirAll(p.ClaudeMain, 0o755)
	os.WriteFile(filepath.Join(p.ClaudeMain, "settings.json"), []byte(`{broken`), 0o644)
	notes, _ := Install(p, opts(t, p))
	if b, _ := os.ReadFile(filepath.Join(p.ClaudeMain, "settings.json")); string(b) != `{broken` || !strings.Contains(strings.Join(notes, "\n"), "not valid JSON") {
		t.Fatalf("settings changed or no note: %q %v", b, notes)
	}
}

func TestDefaultOptionsSandboxNeverRealProfiles(t *testing.T) {
	p := tp(t)
	t.Setenv("BATON_USER_HOME", p.UserHome)
	for _, f := range append(DefaultOptions(p).PowerShellProfiles, DefaultOptions(p).RCFiles...) {
		if !strings.HasPrefix(f, p.UserHome) {
			t.Fatalf("sandbox install would touch %s", f)
		}
	}
}

func TestInstallAddsUsageHookOnce(t *testing.T) {
	p := tp(t)
	os.MkdirAll(p.ClaudeMain, 0o755)
	f := filepath.Join(p.ClaudeMain, "settings.json")
	os.WriteFile(f, []byte(`{"model":"opus","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"mine"}]}],"UserPromptSubmit":[{"hooks":[{"type":"command","command":"other-hook"}]}]}}`), 0o644)
	o := Options{}
	for i := 0; i < 2; i++ {
		if _, err := Install(p, o); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(f)
	s := string(b)
	if strings.Count(s, "baton context --hook") != 1 || !strings.Contains(s, `"startup|clear|compact"`) {
		t.Fatalf("project memory hook missing or doubled:\n%s", s)
	}
	if strings.Count(s, "baton notify --hook") != 1 || !strings.Contains(s, `"Notification"`) {
		t.Fatalf("waiting-alert hook missing or doubled:\n%s", s)
	}
	if strings.Count(s, "baton budget --hook") != 1 || !strings.Contains(s, "other-hook") || !strings.Contains(s, `"mine"`) || !strings.Contains(s, `"model": "opus"`) {
		t.Fatalf("settings:\n%s", s)
	}
	if strings.Index(s, `"model"`) > strings.Index(s, `"hooks"`) {
		t.Fatal("key order changed")
	}
}
