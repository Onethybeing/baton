// Package parity runs the old Node helpers and the Go binary on the same fixture home and
// compares their output. Skipped when node or the old files are missing (after the cutover).
package parity

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	exe   string
	root  string // repo root, where the old .js files live
	reESC = regexp.MustCompile(`\x1b\[[0-9;]*m`)
)

func TestMain(m *testing.M) {
	root, _ = filepath.Abs(filepath.Join("..", ".."))
	dir, _ := os.MkdirTemp("", "parity")
	exe = filepath.Join(dir, "baton")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", exe, filepath.Join(root, "cmd", "baton")).CombinedOutput(); err != nil {
		os.Stderr.Write(out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type home struct{ dir, baton string }

func fixture(t *testing.T) home {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	if _, err := os.Stat(filepath.Join(root, "usage.js")); err != nil {
		t.Skip("old Node files removed")
	}
	h := home{dir: t.TempDir()}
	h.baton = filepath.Join(h.dir, ".baton")
	for _, f := range []string{"accounts.js", "sessions.js", "usage.js", "statusline.js", "mcp-sync.js", "agents.js", "fanout.js"} {
		b, _ := os.ReadFile(filepath.Join(root, f))
		os.MkdirAll(h.baton, 0o755)
		os.WriteFile(filepath.Join(h.baton, f), b, 0o644)
	}
	work := filepath.Join(h.dir, ".claude-work")
	write(t, filepath.Join(h.baton, "accounts.json"), `[
  {"name": "main", "dir": "", "model": "", "effort": "", "folders": [], "agent": "claude"},
  {"name": "work", "dir": `+q(work)+`, "model": "opus", "effort": "high", "folders": [`+q(filepath.Join(h.dir, "proj"))+`], "agent": "claude"},
  {"name": "cx", "dir": `+q(filepath.Join(h.dir, ".codex"))+`, "model": "", "effort": "", "folders": [], "agent": "codex"}
]
`)
	now := time.Now()
	write(t, filepath.Join(h.baton, "usage", "main.json"), `{"updatedAt":`+itoa(now.UnixMilli()-7*60000)+`,"five_hour":{"used_percentage":42.5,"resets_at":`+itoa(now.Unix()+9000)+`},"seven_day":{"used_percentage":10,"resets_at":`+itoa(now.Unix()+300000)+`}}`)
	proj := filepath.Join(h.dir, "proj")
	key := regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(proj, "-")
	write(t, filepath.Join(h.dir, ".claude", "projects", key, "c1.jsonl"), `{"type":"user"}`+"\n"+`{"type":"ai-title","aiTitle":"Login  page"}`)
	write(t, filepath.Join(h.dir, ".claude", "projects", key, "c2.jsonl"), `{"type":"user"}`+"\n"+`{"type":"custom-title","customTitle":"Mine"}`)
	old := now.Add(-time.Hour)
	os.Chtimes(filepath.Join(h.dir, ".claude", "projects", key, "c1.jsonl"), old, old)
	write(t, filepath.Join(h.dir, ".claude.json"), `{"numStartups": 3, "mcpServers": {"git": {"command": "git-mcp", "args": ["--x"]}}, "z": "é/<>"}`)
	write(t, filepath.Join(work, ".claude.json"), `{"mcpServers": {"web": {"url": "https://x"}}}`)
	return h
}

func q(s string) string   { return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"` }
func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func write(t *testing.T, f, s string) {
	os.MkdirAll(filepath.Dir(f), 0o755)
	if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (h home) env(extra ...string) []string {
	return append(os.Environ(), append([]string{"USERPROFILE=" + h.dir, "HOME=" + h.dir, "BATON_HOME=" + h.baton,
		"BATON_USER_HOME=" + h.dir, "CLAUDE_CONFIG_DIR=", "BATON_RUN_ID=", "NO_COLOR=1"}, extra...)...)
}

func run(t *testing.T, h home, stdin string, extraEnv []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Env = h.env(extraEnv...)
	cmd.Dir = filepath.Join(h.dir)
	cmd.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Run()
	return reESC.ReplaceAllString(out.String(), "")
}

func node(t *testing.T, h home, stdin string, env []string, js string, args ...string) string {
	return run(t, h, stdin, env, "node", append([]string{filepath.Join(h.baton, js)}, args...)...)
}

func same(t *testing.T, what, old, new string) {
	t.Helper()
	if strings.TrimSpace(old) == "" {
		t.Fatalf("%s: the Node version printed nothing (fixture broken?)", what)
	}
	if old != new {
		t.Fatalf("%s differs\n--- node\n%q\n--- go\n%q", what, old, new)
	}
}

func TestParityAccountsList(t *testing.T) {
	h := fixture(t)
	same(t, "accounts list", node(t, h, "", nil, "accounts.js", "list"), run(t, h, "", nil, exe, "accounts", "list"))
}

func TestParitySessions(t *testing.T) {
	h := fixture(t)
	proj := filepath.Join(h.dir, "proj")
	same(t, "sessions --tsv", node(t, h, "", nil, "sessions.js", proj, "6", "0", "--tsv"), run(t, h, "", nil, exe, "sessions", proj, "6", "0", "--tsv"))
	same(t, "sessions json", node(t, h, "", nil, "sessions.js", proj), run(t, h, "", nil, exe, "sessions", proj))
}

func TestParityUsage(t *testing.T) {
	h := fixture(t)
	env := []string{"CLAUDE_CONFIG_DIR=" + filepath.Join(h.dir, ".claude-work")}
	same(t, "usage", node(t, h, "", env, "usage.js"), run(t, h, "", env, exe, "usage"))
}

func TestParityStatusline(t *testing.T) {
	h := fixture(t)
	in := `{"session_id":"s-1","model":{"display_name":"Opus"},"rate_limits":{"five_hour":{"used_percentage":95}}}`
	for _, env := range [][]string{{"CLAUDE_CONFIG_DIR=" + filepath.Join(h.dir, ".claude-work")}, {"CLAUDE_CONFIG_DIR=" + filepath.Join(h.dir, ".claude-zed")}, {"FORCE_COLOR=1", "NO_COLOR="}} {
		same(t, "statusline "+strings.Join(env, " "), node(t, h, in, env, "statusline.js"), run(t, h, in, env, exe, "statusline"))
	}
}

func TestParityMCPList(t *testing.T) {
	h := fixture(t)
	same(t, "mcp --list", node(t, h, "", nil, "mcp-sync.js", "--list"), run(t, h, "", nil, exe, "mcp", "--list"))
}

// Sync on two copies of the same fixture: the resulting .claude.json files must be identical.
func TestParityMCPSync(t *testing.T) {
	a, b := fixture(t), fixture(t)
	node(t, a, "", nil, "mcp-sync.js")
	run(t, b, "", nil, exe, "mcp")
	for _, f := range []string{".claude.json", filepath.Join(".claude-work", ".claude.json")} {
		ja, _ := os.ReadFile(filepath.Join(a.dir, f))
		jb, _ := os.ReadFile(filepath.Join(b.dir, f))
		same(t, "mcp sync "+f, string(ja), string(jb))
	}
}

func TestParityFanPlan(t *testing.T) {
	h := fixture(t)
	repo := filepath.Join(h.dir, "proj")
	g := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = repo
		c.Run()
	}
	os.MkdirAll(repo, 0o755)
	g("init", "-q")
	g("config", "user.email", "t@t")
	g("config", "user.name", "t")
	write(t, filepath.Join(repo, "a.txt"), "a")
	g("add", ".")
	g("commit", "-qm", "i")
	c := exec.Command(exe, "fan", "new", "parity plan")
	c.Env, c.Dir = h.env(), repo
	out, _ := c.Output()
	id := strings.Fields(strings.SplitN(string(out), "\n", 2)[0])[1]
	dir := filepath.Join(h.baton, "fanout", id)
	write(t, filepath.Join(dir, "plan.json"), `{"tasks":[{"id":1,"title":"Login API","owns":["src/auth/**"],"account":"work","model":"opus","why":"hard"},{"id":2,"title":"Tests","owns":["src/**"],"account":"cx","why":"mechanical"},{"id":3,"title":"Docs","owns":["docs/a.md"],"account":"ghost"}]}`)
	write(t, filepath.Join(dir, "brief.md"), strings.Repeat("brief ", 100))
	write(t, filepath.Join(dir, "card-1.md"), "card one")
	write(t, filepath.Join(dir, "card-2.md"), "card two two")
	same(t, "fan plan", node(t, h, "", nil, "fanout.js", "plan", id), run(t, h, "", nil, exe, "fan", "plan", id))
}
