package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/search"
	"strings"
	"testing"
	"time"
)

func TestVersionCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, &out, &errOut); code != 0 || out.String() != "baton "+version+"\n" {
		t.Fatalf("code %d, out %q", code, out.String())
	}
}

func TestVersionJSON(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version", "--json"}, &out, &errOut); code != 0 || errOut.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, errOut.String())
	}
	var got map[string]string
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("version --json: %v (output %q)", err, out.String())
	}
	want := map[string]string{"version": version, "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestVersionHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version", "--help"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "--json") {
		t.Fatalf("code %d, usage %q", code, out.String())
	}
}

func TestAccountsList(t *testing.T) {
	uh := t.TempDir()
	t.Setenv("BATON_USER_HOME", uh)
	t.Setenv("BATON_HOME", uh+"/.baton")
	os.MkdirAll(uh+"/.baton", 0o755)
	os.WriteFile(uh+"/.baton/accounts.json", []byte(`[{"name":"main","dir":"","agent":"claude","folders":["D:\\a","D:\\b"]},{"name":"cx","dir":"X","model":"o3","agent":"codex"}]`), 0o644)
	var out, errOut bytes.Buffer
	if code := run([]string{"accounts", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("code %d: %s", code, errOut.String())
	}
	want := "main\x1f\x1f\x1f\x1f\x1fD:\\a|D:\\b\x1fclaude\ncx\x1fX\x1fo3\x1f\x1fcodex\x1f\x1fcodex\n"
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}
}

func TestUnknownCommandUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"nonsense-cmd"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "usage") {
		t.Fatalf("code %d, err %q", code, errOut.String())
	}
}

func sandbox(t *testing.T) string {
	uh := t.TempDir()
	t.Setenv("BATON_USER_HOME", uh)
	t.Setenv("BATON_HOME", uh+"/.baton")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	return uh
}

func TestSubcommandHelp(t *testing.T) {
	commands := []string{
		"find", "note", "context", "budget", "memory", "doctor", "notify", "ps", "vscode", "fan",
		"install", "shell-init", "completion", "usage", "statusline", "sessions", "handoff",
		"agents", "accounts", "mcp", "version", "export",
	}
	for _, cmd := range commands {
		for _, flag := range []string{"--help", "-h"} {
			t.Run(cmd+"/"+flag, func(t *testing.T) {
				home := sandbox(t)
				t.Setenv("APPDATA", home)
				t.Setenv("XDG_CONFIG_HOME", home)
				t.Chdir(t.TempDir())
				var out, errOut bytes.Buffer
				code := runWithStdin([]string{cmd, flag}, strings.NewReader(""), &out, &errOut)
				if code != 0 || errOut.Len() != 0 || !strings.HasPrefix(out.String(), "usage: baton "+cmd) {
					t.Errorf("code %d, stdout %q, stderr %q", code, out.String(), errOut.String())
				}
				if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
					t.Errorf("expected an untouched home, got %v, err %v", entries, err)
				}
			})
		}
	}
}

func TestUsageCommand(t *testing.T) {
	sandbox(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"usage"}, &out, &errOut); code != 0 || !strings.HasPrefix(out.String(), "Account  5h used") || !strings.Contains(out.String(), "* main") {
		t.Fatalf("code %d out %q err %q", code, out.String(), errOut.String())
	}
}

func TestSessionsCommand(t *testing.T) {
	uh := sandbox(t)
	d := uh + "/.claude/projects/C--x"
	os.MkdirAll(d, 0o755)
	os.WriteFile(d+"/abc.jsonl", []byte(`{"type":"user"}`+"\n"+`{"type":"ai-title","aiTitle":"Hi"}`), 0o644)
	var out, errOut bytes.Buffer
	if code := run([]string{"sessions", `C:\x`, "6", "0", "--tsv"}, &out, &errOut); code != 0 || !strings.HasPrefix(out.String(), "abc\t") || !strings.HasSuffix(out.String(), "\tHi") {
		t.Fatalf("tsv: code %d %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	run([]string{"sessions", `C:\x`}, &out, &errOut)
	if !strings.HasPrefix(out.String(), `[{"id":"abc","mtime":`) {
		t.Fatalf("json: %q", out.String())
	}
}

func TestMCPCommand(t *testing.T) {
	sandbox(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"mcp", "--list"}, &out, &errOut); code != 0 || out.String() != "No user-level MCP servers.\n" {
		t.Fatalf("list: %d %q", code, out.String())
	}
	if code := run([]string{"mcp", "--remove"}, &out, &errOut); code != 1 {
		t.Fatalf("remove without a name: code %d", code)
	}
}

func TestStatuslineCommand(t *testing.T) {
	sandbox(t)
	t.Setenv("NO_COLOR", "1")
	var out, errOut bytes.Buffer
	if code := runWithStdin([]string{"statusline"}, strings.NewReader(`{"model":{"display_name":"Opus"}}`), &out, &errOut); code != 0 || out.String() != "● default | Opus" { // no accounts.json yet: same as statusline.js
		t.Fatalf("code %d out %q err %q", code, out.String(), errOut.String())
	}
}

func TestHandoffAndAgentsCommands(t *testing.T) {
	uh := sandbox(t)
	os.MkdirAll(uh+"/proj", 0o755)
	var out, errOut bytes.Buffer
	if code := run([]string{"handoff", uh + "/proj", "codex", "cx", "-", "-"}, &out, &errOut); code != 0 || !strings.HasPrefix(out.String(), "Continue the work in this folder.") {
		t.Fatalf("handoff: %d %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := run([]string{"agents", "installed"}, &out, &errOut); code != 0 {
		t.Fatalf("agents installed: %d %q", code, errOut.String())
	}
}

func TestShellInitCommand(t *testing.T) {
	sandbox(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"shell-init", "powershell"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "function global:cc") {
		t.Fatalf("code %d out %q", code, out.String())
	}
	out.Reset()
	if code := run([]string{"shell-init", "fish"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "complete -c baton") {
		t.Fatalf("fish: code %d out %q", code, out.String())
	}
	if code := run([]string{"shell-init", "unknown"}, &out, &errOut); code != 2 {
		t.Fatalf("unknown shell: code %d", code)
	}
}

func TestFanRunIDOpensThatRun(t *testing.T) {
	uh := sandbox(t)
	d := uh + "/.baton/fanout/261203-1200-demo"
	os.MkdirAll(d, 0o755)
	os.WriteFile(d+"/run.json", []byte(`{"goal":"demo goal","repo":".","base":"x"}`), 0o644)
	var out, errOut bytes.Buffer
	if code := run([]string{"fan", "261203-1200-demo"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "run 261203-1200-demo · demo goal") {
		t.Fatalf("code %d out %q err %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := run([]string{"fan", "help"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "baton fan new <goal>") {
		t.Fatalf("help: code %d out %q", code, out.String())
	}
}

func TestAccountsSubcommands(t *testing.T) {
	uh := sandbox(t)
	os.MkdirAll(uh+"/.codex", 0o755)
	var out, errOut bytes.Buffer
	do := func(args ...string) int {
		out.Reset()
		errOut.Reset()
		return run(append([]string{"accounts"}, args...), &out, &errOut)
	}
	if do("add", "work") != 0 || !strings.Contains(out.String(), ".claude-work") {
		t.Fatalf("add: %q %q", out.String(), errOut.String())
	}
	if _, err := os.Lstat(uh + "/.claude-work/projects"); err != nil {
		t.Fatal("new Claude account not linked to the shared folders")
	}
	if do("add", "cx", "codex") != 0 || !strings.Contains(out.String(), ".codex") {
		t.Fatalf("add codex: %q", out.String())
	}
	if do("rename", "work", "job") != 0 || do("bind", "job", uh+"/proj") != 0 || do("defaults", "job", "opus", "high") != 0 {
		t.Fatalf("rename/bind/defaults: %q", errOut.String())
	}
	do("list")
	if !strings.Contains(out.String(), "job\x1f") || !strings.Contains(out.String(), "\x1fopus\x1fhigh\x1f") {
		t.Fatalf("list after changes: %q", out.String())
	}
	if do("remove", "job") != 2 || !strings.Contains(errOut.String(), "--yes") {
		t.Fatalf("remove without --yes must refuse: %q", errOut.String())
	}
	if do("remove", "job", "--yes") != 0 {
		t.Fatalf("remove: %q", errOut.String())
	}
	if _, err := os.Stat(uh + "/.claude-work"); !os.IsNotExist(err) {
		t.Fatal("account folder not deleted")
	}
	if do("remove", "cx", "--yes") != 0 || !strings.Contains(out.String(), "Kept") {
		t.Fatalf("remove codex: %q", out.String())
	}
	if _, err := os.Stat(uh + "/.codex"); err != nil {
		t.Fatal("codex's own folder deleted")
	}
	if do("remove", "main", "--yes") != 1 {
		t.Fatal("main account removed")
	}
}

func TestDoctorCommand(t *testing.T) {
	uh := sandbox(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"doctor"}, &out, &errOut); code != 1 || !strings.Contains(out.String(), "Status line") || !strings.Contains(out.String(), "baton install") {
		t.Fatalf("doctor: code %d %q", code, out.String())
	}
	out.Reset()
	run([]string{"doctor", "--fix"}, &out, &errOut)
	if b, _ := os.ReadFile(uh + "/.claude/settings.json"); !strings.Contains(string(b), "baton statusline") {
		t.Fatalf("--fix did not install: %q", out.String())
	}
}

func TestUsageHistoryCommand(t *testing.T) {
	sandbox(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"usage", "--history"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "Last 7 days") {
		t.Fatalf("code %d %q", code, out.String())
	}
}

func TestNotifyCommand(t *testing.T) {
	uh := sandbox(t)
	log := uh + "/notes.log"
	t.Setenv("BATON_NOTIFY_LOG", log)
	var out, errOut bytes.Buffer
	if code := run([]string{"notify", "on"}, &out, &errOut); code != 0 {
		t.Fatalf("on: %d %q", code, errOut.String())
	}
	run([]string{"notify", "test"}, &out, &errOut)
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), "baton: notifications work") {
		t.Fatalf("test notification missing: %q", b)
	}
	out.Reset()
	run([]string{"notify"}, &out, &errOut)
	if !strings.Contains(out.String(), "on") {
		t.Fatalf("status: %q", out.String())
	}
	run([]string{"notify", "off"}, &out, &errOut)
	out.Reset()
	run([]string{"notify"}, &out, &errOut)
	if !strings.Contains(out.String(), "off") {
		t.Fatalf("status after off: %q", out.String())
	}
}

func TestFindJSON(t *testing.T) {
	uh := sandbox(t)
	d := filepath.Join(uh, ".claude", "projects", "C--app")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	chat := `{"type":"user","cwd":"C:/app","message":{"content":"private request"}}` + "\n" + `{"type":"ai-title","aiTitle":"Login bug"}`
	if err := os.WriteFile(filepath.Join(d, "c1.jsonl"), []byte(chat), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if code := run([]string{"find", "login", "bug", "--json"}, &out, &errOut); code != 0 {
		t.Fatalf("code %d: %s", code, errOut.String())
	}
	var hits []map[string]any
	if err := json.Unmarshal(out.Bytes(), &hits); err != nil || len(hits) != 1 {
		t.Fatalf("hits: %q (%v)", out.String(), err)
	}
	h := hits[0]
	ms, ok := h["time"].(float64)
	if len(h) != 6 || h["agent"] != "claude" || h["account"] != "" || h["id"] != "c1" ||
		h["folder"] != "C:/app" || h["title"] != "Login bug" || !ok || ms <= 0 {
		t.Fatalf("unexpected hit: %v", h)
	}
	out.Reset()
	if code := run([]string{"find", "--json", "no-match"}, &out, &errOut); code != 0 || strings.TrimSpace(out.String()) != "[]" {
		t.Fatalf("empty results: code %d, %q", code, out.String())
	}
	if code := run([]string{"find", "--json"}, &out, &errOut); code != 2 {
		t.Fatalf("missing query: code %d", code)
	}
}

func TestFindJSONLiteralAndPromptFallback(t *testing.T) {
	uh := sandbox(t)
	d := filepath.Join(uh, ".claude", "projects", "C--app")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	chat := `{"type":"user","cwd":"C:/app","message":{"content":"parse --json output and --help"}}` + "\n" +
		`{"type":"last-prompt","lastPrompt":"private   prompt"}`
	if err := os.WriteFile(filepath.Join(d, "c1.jsonl"), []byte(chat), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"find", "--json", "--", "--json"}, {"find", "--json", "--", "--help"}, {"find", "parse", "--json"}} {
		var out, errOut bytes.Buffer
		var hits []map[string]any
		code := run(args, &out, &errOut)
		if code != 0 || json.Unmarshal(out.Bytes(), &hits) != nil || len(hits) != 1 ||
			hits[0]["id"] != "c1" || hits[0]["title"] != "" {
			t.Errorf("%v: code %d, out %q, err %q", args, code, out.String(), errOut.String())
		}
	}
	for _, args := range [][]string{{"find", "--", "--json"}, {"find", "parse", "--json", "output"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 0 || !strings.Contains(out.String(), "private prompt") {
			t.Errorf("%v: code %d, out %q, err %q", args, code, out.String(), errOut.String())
		}
	}
}

func TestFindCommand(t *testing.T) {
	uh := sandbox(t)
	d := uh + "/.claude/projects/C--app"
	os.MkdirAll(d, 0o755)
	os.WriteFile(d+"/c1.jsonl", []byte(`{"type":"user","cwd":"C:/app","message":{"content":"fix the login bug"}}`+"\n"+`{"type":"ai-title","aiTitle":"Login bug"}`), 0o644)
	var out, errOut bytes.Buffer
	if code := run([]string{"find", "login"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "Login bug") || !strings.Contains(out.String(), "baton --resume c1") {
		t.Fatalf("code %d %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := run([]string{"find", "zzz-nothing"}, &out, &errOut); code != 1 || !strings.Contains(out.String(), "No chats match") {
		t.Fatalf("no match: code %d %q", code, out.String())
	}
	if code := run([]string{"find"}, &out, &errOut); code != 2 {
		t.Fatalf("no query: code %d", code)
	}
}

func TestMemoryCommand(t *testing.T) {
	sandbox(t)
	d := t.TempDir()
	os.WriteFile(d+"/AGENTS.md", []byte("rules\n"), 0o644)
	old, _ := os.Getwd()
	os.Chdir(d)
	defer os.Chdir(old)
	var out, errOut bytes.Buffer
	if code := run([]string{"memory"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "AGENTS.md") || !strings.Contains(out.String(), "newest") {
		t.Fatalf("status: %d %q", code, out.String())
	}
	out.Reset()
	run([]string{"memory", "sync"}, &out, &errOut)
	if _, err := os.Stat(d + "/CLAUDE.md"); err == nil || !strings.Contains(out.String(), "dry run") {
		t.Fatalf("dry run wrote or no notice: %q", out.String())
	}
	run([]string{"memory", "sync", "--write"}, &out, &errOut)
	if b, _ := os.ReadFile(d + "/CLAUDE.md"); string(b) != "rules\n" {
		t.Fatalf("CLAUDE.md = %q", b)
	}
}

func TestHandoffExportImportFlags(t *testing.T) {
	sandbox(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"handoff", "--import"}, &out, &errOut); code != 2 {
		t.Fatalf("--import without a file: code %d", code)
	}
	d := t.TempDir()
	old, _ := os.Getwd()
	os.Chdir(d)
	defer os.Chdir(old)
	if code := run([]string{"handoff", "--export"}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "git repository") {
		t.Fatalf("export outside a repo: code %d %q", code, errOut.String())
	}
}

func TestExportDefaultGoesOutsideTheRepo(t *testing.T) {
	sandbox(t)
	parent := t.TempDir()
	repo := parent + "/proj"
	os.MkdirAll(repo, 0o755)
	for _, a := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}, {"commit", "-q", "--allow-empty", "-m", "i"}} {
		c := exec.Command("git", a...)
		c.Dir = repo
		c.Run()
	}
	old, _ := os.Getwd()
	os.Chdir(repo)
	defer os.Chdir(old)
	var out, errOut bytes.Buffer
	if code := run([]string{"handoff", "--export"}, &out, &errOut); code != 0 {
		t.Fatalf("export: %q", errOut.String())
	}
	if m, _ := filepath.Glob(parent + "/proj-handoff-*.zip"); len(m) != 1 {
		t.Fatalf("default bundle not next to the repo: %q", out.String())
	}
	if m, _ := filepath.Glob(repo + "/*.zip"); len(m) != 0 {
		t.Fatal("bundle written inside the repo")
	}
}

func TestOpenHitWithUnreadableAccounts(t *testing.T) {
	uh := sandbox(t)
	os.MkdirAll(uh+"/.baton/accounts.json", 0o755) // a folder: reading it fails
	var out, errOut bytes.Buffer
	if code := openHit(paths.FromEnv(), search.Hit{Agent: "claude", ID: "c1", Folder: uh}, &out, &errOut); code != 1 {
		t.Fatalf("code %d", code)
	}
}

func TestDoctorFixRepairsWarnings(t *testing.T) {
	uh := sandbox(t)
	var out, errOut bytes.Buffer
	run([]string{"doctor", "--fix"}, &out, &errOut) // full install
	skill := uh + "/.claude/skills/baton-setup/SKILL.md"
	os.WriteFile(skill, []byte("old skill"), 0o644) // only a warning is left
	out.Reset()
	run([]string{"doctor", "--fix"}, &out, &errOut)
	if b, _ := os.ReadFile(skill); string(b) == "old skill" {
		t.Fatalf("--fix left the outdated skill: %q", out.String())
	}
}

func TestJSONOutputs(t *testing.T) {
	uh := sandbox(t)
	os.MkdirAll(uh+"/.baton/usage", 0o755)
	proj := filepath.Join(uh, "proj")
	os.MkdirAll(proj, 0o755)
	list, _ := json.Marshal([]map[string]any{{"name": "main", "dir": "", "agent": "claude", "folders": []string{proj}}, {"name": "cx", "dir": "X", "model": "o3", "agent": "codex"}})
	os.WriteFile(uh+"/.baton/accounts.json", list, 0o644)
	os.WriteFile(uh+"/.baton/usage/main.json", []byte(`{"five_hour":{"used_percentage":42,"resets_at":1900000000.5},"updatedAt":1800000000000}`), 0o644)
	d := uh + "/.baton/fanout/261203-1200-demo"
	os.MkdirAll(d, 0o755)
	os.WriteFile(d+"/run.json", []byte(`{"goal":"demo goal","repo":".","base":"x"}`), 0o644)
	os.WriteFile(d+"/plan.json", []byte(`{"tasks":[{"id":1,"title":"A"},{"id":2,"title":"B"}]}`), 0o644)

	get := func(args ...string) any {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 0 {
			t.Fatalf("%v: code %d err %q", args, code, errOut.String())
		}
		var v any
		if err := json.Unmarshal(out.Bytes(), &v); err != nil {
			t.Fatalf("%v: not JSON: %q", args, out.String())
		}
		return v
	}
	acc := get("accounts", "list", "--json").([]any)
	if len(acc) != 2 || acc[0].(map[string]any)["name"] != "main" || acc[1].(map[string]any)["model"] != "o3" || len(acc[0].(map[string]any)["folders"].([]any)) != 1 {
		t.Fatalf("accounts: %v", acc)
	}
	use := get("usage", "--json").([]any)
	u := use[0].(map[string]any)
	if len(use) != 1 || u["name"] != "main" || u["current"] != true || u["five_hour"].(map[string]any)["used_percentage"] != 42.0 || u["seven_day"] != nil || u["updated_at"] != 1800000000000.0 {
		t.Fatalf("usage: %v", use)
	}
	runs := get("fan", "list", "--json").([]any)
	r := runs[0].(map[string]any)
	if len(runs) != 1 || r["id"] != "261203-1200-demo" || r["goal"] != "demo goal" || r["done"] != 0.0 || r["total"] != 2.0 {
		t.Fatalf("fan list: %v", runs)
	}
	sandbox(t) // no accounts, no runs: still valid JSON
	if v := get("fan", "list", "--json"); len(v.([]any)) != 0 {
		t.Fatalf("empty fan list: %v", v)
	}
}

func TestCompletionCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"completion", "bash"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "complete -o default -F _baton baton") {
		t.Fatalf("code %d out %q", code, out.String())
	}
	if code := run([]string{"completion"}, &out, &errOut); code != 2 {
		t.Fatalf("no shell: code %d", code)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }

func TestJSONErrors(t *testing.T) {
	if printJSON(failWriter{}, []int{1}) == 0 {
		t.Fatal("a failed write must fail the command")
	}
	uh := sandbox(t)
	os.MkdirAll(uh+"/.baton/accounts.json", 0o755) // unreadable: a folder
	var out, errOut bytes.Buffer
	if code := run([]string{"usage", "--json"}, &out, &errOut); code == 0 {
		t.Fatalf("broken accounts.json must fail, got %q", out.String())
	}
}

func TestAccountsSeparateCommand(t *testing.T) {
	uh := sandbox(t)
	var out, errOut bytes.Buffer
	run([]string{"accounts", "add", "work"}, &out, &errOut)
	out.Reset()
	if code := run([]string{"accounts", "separate", "work", "on"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "separate") {
		t.Fatalf("on: code %d out %q err %q", code, out.String(), errOut.String())
	}
	if _, err := os.Lstat(filepath.Join(uh, ".claude-work", "projects")); err == nil {
		t.Fatal("shared chat folder still linked")
	}
	out.Reset()
	run([]string{"accounts", "list", "--json"}, &out, &errOut)
	if !strings.Contains(out.String(), `"separate": true`) {
		t.Fatalf("list --json: %s", out.String())
	}
	if code := run([]string{"accounts", "separate", "main", "on"}, &out, &errOut); code == 0 {
		t.Fatal("main cannot be separate")
	}
	if code := run([]string{"accounts", "separate", "work", "maybe"}, &out, &errOut); code != 2 {
		t.Fatalf("bad value: code %d", code)
	}
}

func TestNoteAndContextCommands(t *testing.T) {
	uh := sandbox(t)
	for _, v := range []string{"CLAUDECODE", "CODEX_HOME", "COPILOT_HOME", "GEMINI_CLI_HOME"} {
		t.Setenv(v, "") // the author is detected from these
	}
	work := filepath.Join(uh, ".claude-work")
	list, _ := json.Marshal([]map[string]any{{"name": "main", "dir": "", "agent": "claude"}, {"name": "work", "dir": work, "agent": "claude"}})
	os.MkdirAll(filepath.Join(uh, ".baton"), 0o755)
	os.WriteFile(filepath.Join(uh, ".baton", "accounts.json"), list, 0o644)
	os.WriteFile(filepath.Join(uh, ".baton", "last.txt"), []byte("main"), 0o644) // another terminal used main last
	dir := t.TempDir()
	t.Chdir(dir)
	var out, errOut bytes.Buffer
	if code := run([]string{"note", "decision", "use", "sqlite"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "#1") {
		t.Fatalf("note: %d %q %q", code, out.String(), errOut.String())
	}
	run([]string{"note", "todo", "add rate limit"}, &out, &errOut)
	run([]string{"note", "just a remark"}, &out, &errOut) // no kind: a plain note
	out.Reset()
	if code := run([]string{"note", "done", "2"}, &out, &errOut); code != 0 {
		t.Fatalf("done: %d %q", code, errOut.String())
	}
	out.Reset()
	run([]string{"context"}, &out, &errOut)
	c := out.String()
	if !strings.Contains(c, "use sqlite (you,") || !strings.Contains(c, "just a remark") || strings.Contains(c, "add rate limit") {
		t.Fatalf("context:\n%s", c)
	}
	if code := run([]string{"note"}, &out, &errOut); code != 2 {
		t.Fatalf("empty note: code %d", code)
	}
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CONFIG_DIR", work) // this Claude runs as work
	out.Reset()
	run([]string{"note", "gotcha", "flaky test"}, &out, &errOut)
	out.Reset()
	run([]string{"context"}, &out, &errOut)
	if !strings.Contains(out.String(), "flaky test (claude (work)") {
		t.Fatalf("a note written from Claude Code should say so:\n%s", out.String())
	}
}

func TestBudgetCommand(t *testing.T) {
	uh := sandbox(t)
	work := filepath.Join(uh, ".claude-work")
	list, _ := json.Marshal([]map[string]any{{"name": "main", "dir": "", "agent": "claude"}, {"name": "work", "dir": work, "agent": "claude"}})
	os.MkdirAll(filepath.Join(uh, ".baton", "usage"), 0o755)
	os.WriteFile(filepath.Join(uh, ".baton", "accounts.json"), list, 0o644)
	os.WriteFile(filepath.Join(uh, ".baton", "usage", "work.json"), []byte(`{"five_hour":{"used_percentage":85},"updatedAt":1}`), 0o644)
	os.WriteFile(filepath.Join(uh, ".baton", "usage", "main.json"), []byte(`{"five_hour":{"used_percentage":10},"updatedAt":1}`), 0o644)
	t.Setenv("CLAUDE_CONFIG_DIR", work)
	var out, errOut bytes.Buffer
	if code := run([]string{"budget", "--hook"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "work: 5h 85% used") {
		t.Fatalf("work at 85%%: %d %q", code, out.String())
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "") // main, at 10%
	out.Reset()
	if code := run([]string{"budget", "--hook"}, &out, &errOut); code != 0 || out.Len() != 0 {
		t.Fatalf("main at 10%%: the hook prints nothing, got %q", out.String())
	}
	if code := run([]string{"budget"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "main: 5h 10% used") {
		t.Fatalf("manual view: %q", out.String())
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(uh, ".claude")) // main, named explicitly
	out.Reset()
	if code := run([]string{"budget"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "main: 5h 10% used") {
		t.Fatalf("CLAUDE_CONFIG_DIR set to the main folder: %q", out.String())
	}
}

func TestContextHook(t *testing.T) {
	sandbox(t)
	t.Setenv("CLAUDECODE", "")
	t.Chdir(t.TempDir())
	var out, errOut bytes.Buffer
	if code := run([]string{"context", "--hook"}, &out, &errOut); code != 0 || out.Len() != 0 {
		t.Fatalf("no notes: the start hook prints nothing, got %d %q", code, out.String())
	}
	run([]string{"note", "decision", "keep the API in Go"}, &out, &errOut)
	out.Reset()
	run([]string{"context", "--hook"}, &out, &errOut)
	if !strings.Contains(out.String(), "[baton] Shared project memory") || !strings.Contains(out.String(), "keep the API in Go") {
		t.Fatalf("start hook: %q", out.String())
	}
}

func TestContextHookStaysUnderClaudesLimit(t *testing.T) {
	sandbox(t)
	t.Setenv("CLAUDECODE", "")
	t.Chdir(t.TempDir())
	var out, errOut bytes.Buffer
	long := strings.Repeat("x", 290)
	for _, k := range []string{"decision", "todo", "gotcha", "note"} {
		for i := 0; i < 20; i++ {
			run([]string{"note", k, fmt.Sprint(i, long)}, &out, &errOut)
		}
	}
	out.Reset()
	run([]string{"context", "--hook"}, &out, &errOut)
	if n := len(out.String()); n > 9500 || !strings.Contains(out.String(), "baton context") {
		t.Fatalf("hook output is %d chars; Claude Code truncates hook output over 10,000", n)
	}
}

func TestFindKeepsLiteralDashes(t *testing.T) {
	uh := sandbox(t)
	d := filepath.Join(uh, ".claude", "projects", "C--app")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	for id, prompt := range map[string]string{"literal": "release --", "other": "release"} {
		line := `{"type":"user","cwd":"C:/app","message":{"content":"` + prompt + `"}}`
		if err := os.WriteFile(filepath.Join(d, id+".jsonl"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"find", "--"}, {"find", "release", "--"}, {"find", "--json", "--"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 0 || !strings.Contains(out.String(), "literal") || strings.Contains(out.String(), "other") {
			t.Errorf("%v: code %d, out %q, err %q", args, code, out.String(), errOut.String())
		}
	}
}

func TestDoctorJSON(t *testing.T) {
	for _, args := range [][]string{{"--json"}, {"--json", "--fix"}, {"--fix", "--json"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			sandbox(t)
			var out, errOut bytes.Buffer
			code := run(append([]string{"doctor"}, args...), &out, &errOut)
			var rows []map[string]string
			if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
				t.Fatal(err)
			}
			want := "fail"
			if len(args) == 2 {
				want = "ok"
				if errOut.Len() == 0 {
					t.Error("missing repair notes on stderr")
				}
			} else if code != 1 {
				t.Errorf("exit code %d for failed checks", code)
			}
			for _, row := range rows {
				if row["name"] == "Status line" {
					if row["status"] != want || row["detail"] == "" || len(row) != 3 {
						t.Fatalf("want %s status line, got %v", want, row)
					}
					return
				}
			}
			t.Fatal("no status line check")
		})
	}
}

func TestDoctorInvalidFlagDoesNotInstall(t *testing.T) {
	uh := sandbox(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"doctor", "--fix", "--typo"}, &out, &errOut); code != 2 {
		t.Fatalf("code %d", code)
	}
	if _, err := os.Stat(filepath.Join(uh, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Error("unexpected install")
	}
}

func TestAccountsTable(t *testing.T) {
	uh := sandbox(t)
	dir := filepath.Join(uh, ".baton")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data := `[{"name":"main","agent":"claude","folders":["D:/a","D:/b","dir\nwith\ttabs\f\r\u001b"]},{"name":"personal","agent":"codex"}]`
	if err := os.WriteFile(filepath.Join(dir, "accounts.json"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"accounts", "list", "--table"}, &out, &errOut); code != 0 {
		t.Fatalf("code %d: %s", code, errOut.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "Email") || !strings.Contains(lines[1], `D:/a, D:/b, dir\nwith\ttabs\f\r\x1b`) ||
		strings.Index(lines[0], "Tool") != strings.Index(lines[1], "claude") || strings.Index(lines[1], "claude") != strings.Index(lines[2], "codex") ||
		strings.ContainsAny(out.String(), "\x1f\t") || !strings.HasSuffix(lines[2], "-") {
		t.Fatalf("table = %q", out.String())
	}
}

func TestContextJSON(t *testing.T) {
	sandbox(t)
	t.Chdir(t.TempDir())
	var out, errOut bytes.Buffer
	run([]string{"note", "todo", "ship", "it"}, &out, &errOut)
	out.Reset()
	var v map[string][]map[string]any
	if code := run([]string{"context", "--json"}, &out, &errOut); code != 0 || json.Unmarshal(out.Bytes(), &v) != nil {
		t.Fatalf("code %d out %q", code, out.String())
	}
	if len(v["open_todos"]) != 1 || v["open_todos"][0]["text"] != "ship it" || v["open_todos"][0]["id"] != float64(1) || v["decisions"] == nil {
		t.Fatalf("%v", v)
	}
}

func TestPs(t *testing.T) {
	uh := sandbox(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"ps"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "No Claude Code sessions are running") {
		t.Fatalf("empty: code %d out %q err %q", code, out.String(), errOut.String())
	}
	dir := filepath.Join(uh, ".claude", "sessions")
	os.MkdirAll(dir, 0o755)
	s := fmt.Sprintf(`{"pid":%d,"sessionId":"s1","cwd":"/src/api","status":"waiting","name":"fix login","updatedAt":%d}`, os.Getpid(), time.Now().UnixMilli())
	os.WriteFile(filepath.Join(dir, "s1.json"), []byte(s), 0o600)
	out.Reset()
	if code := run([]string{"ps"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "needs permission") || !strings.Contains(out.String(), "fix login") || !strings.Contains(out.String(), "1 needs you") {
		t.Fatalf("table: code %d out %q", code, out.String())
	}
	out.Reset()
	var rows []map[string]any
	if code := run([]string{"ps", "--json"}, &out, &errOut); code != 0 || json.Unmarshal(out.Bytes(), &rows) != nil || len(rows) != 1 || rows[0]["needs_you"] != true || rows[0]["account"] != "main" {
		t.Fatalf("json: code %d out %q", code, out.String())
	}
	if code := run([]string{"ps", "--bogus"}, &out, &errOut); code != 2 {
		t.Fatalf("bad flag: code %d", code)
	}
	acc := filepath.Join(uh, ".baton", "accounts.json") // the runs above saved the default list
	if err := os.Remove(acc); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(acc, 0o755); err != nil { // unreadable (a damaged file is repaired by Load)
		t.Fatal(err)
	}
	errOut.Reset()
	if code := run([]string{"ps"}, &out, &errOut); code != 1 || errOut.Len() == 0 {
		t.Fatalf("an unreadable accounts.json must fail, not list main only: code %d err %q", code, errOut.String())
	}
}

func TestVSCodeCommand(t *testing.T) {
	uh := sandbox(t)
	t.Setenv("APPDATA", filepath.Join(uh, "AppData"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(uh, ".config"))
	os.MkdirAll(filepath.Join(uh, ".baton"), 0o755)
	os.WriteFile(filepath.Join(uh, ".baton", "accounts.json"), []byte(`[{"name":"main","agent":"claude"},{"name":"work","dir":"`+filepath.ToSlash(filepath.Join(uh, ".claude-work"))+`","agent":"claude"},{"name":"cx","agent":"codex"}]`), 0o644)
	var out, errOut bytes.Buffer
	if code := run([]string{"vscode", "work"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "work") {
		t.Fatalf("set: code %d out %q err %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := run([]string{"vscode"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "'work'") {
		t.Fatalf("show: %q", out.String())
	}
	if code := run([]string{"vscode", "cx"}, &out, &errOut); code != 1 {
		t.Fatalf("a Codex account cannot drive the Claude extension: code %d", code)
	}
	out.Reset()
	if code := run([]string{"vscode", "off"}, &out, &errOut); code != 0 {
		t.Fatalf("off: code %d %q", code, errOut.String())
	}
	out.Reset()
	run([]string{"vscode"}, &out, &errOut)
	if !strings.Contains(out.String(), "'main'") {
		t.Fatalf("after off: %q", out.String())
	}
}

func TestNotifyHook(t *testing.T) {
	sandbox(t)
	log := filepath.Join(t.TempDir(), "notes.log")
	t.Setenv("BATON_NOTIFY_LOG", log)
	in := `{"hook_event_name":"Notification","message":"Claude needs your permission to use Bash","cwd":"/src/api","session_id":"s1"}`
	var out, errOut bytes.Buffer
	if code := runWithStdin([]string{"notify", "--hook"}, strings.NewReader(in), &out, &errOut); code != 0 || out.Len() != 0 {
		t.Fatalf("off: code %d out %q", code, out.String())
	}
	if b, _ := os.ReadFile(log); len(b) != 0 {
		t.Fatalf("notifications are off, but one was sent: %s", b)
	}
	run([]string{"notify", "on"}, &out, &errOut)
	out.Reset()
	if code := runWithStdin([]string{"notify", "--hook"}, strings.NewReader(in), &out, &errOut); code != 0 || out.Len() != 0 {
		t.Fatalf("on: code %d out %q", code, out.String())
	}
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), "permission to use Bash") || !strings.Contains(string(b), "api") {
		t.Fatalf("alert: %q", b)
	}
	before, _ := os.ReadFile(log)
	for _, bad := range []string{"not json", `{"message":""}`} {
		out.Reset()
		errOut.Reset()
		if code := runWithStdin([]string{"notify", "--hook"}, strings.NewReader(bad), &out, &errOut); code != 0 || out.Len() != 0 || errOut.Len() != 0 {
			t.Fatalf("%q: a hook must never fail Claude or print: code %d out %q err %q", bad, code, out.String(), errOut.String())
		}
		if after, _ := os.ReadFile(log); !bytes.Equal(after, before) {
			t.Fatalf("%q sent an alert: %q", bad, after[len(before):])
		}
	}
}
