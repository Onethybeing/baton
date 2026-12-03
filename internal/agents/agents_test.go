package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/Onethybeing/baton/internal/paths"
)

func tp(t *testing.T) paths.Paths {
	uh := t.TempDir()
	return paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
}

func write(t *testing.T, f string, data []byte, mt time.Time) {
	t.Helper()
	os.MkdirAll(filepath.Dir(f), 0o755)
	if err := os.WriteFile(f, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if !mt.IsZero() {
		os.Chtimes(f, mt, mt)
	}
}

func jsonPath(s string) string { return strings.ReplaceAll(s, `\`, `\\`) }

func codexLog(cwd string) string {
	return strings.Join([]string{
		`{"type":"session_meta","payload":{"id":"abc","cwd":"` + jsonPath(cwd) + `"}}`,
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"add a signup button"}]}}}`,
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"<environment_context>x</environment_context>"}]}}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Added the signup button."}]}}`,
	}, "\n")
}

func TestCodexReaderZst(t *testing.T) {
	home := t.TempDir()
	folder := filepath.Join(t.TempDir(), "proj")
	enc, _ := zstd.NewWriter(nil)
	write(t, filepath.Join(home, "sessions", "2026", "12", "03", "rollout-2026-12-03T10-00-00-abc.jsonl.zst"), enc.EncodeAll([]byte(codexLog(folder)), nil), time.Time{})
	write(t, filepath.Join(home, "sessions", "2026", "12", "01", "rollout-2026-12-01T10-00-00-old.jsonl"), []byte(codexLog(filepath.Join(folder, "other"))), time.Time{})
	write(t, filepath.Join(home, "session_index.jsonl"), []byte(`{"id":"abc","thread_name":"first"}`+"\n"+`{"id":"abc","thread_name":"Signup button"}`), time.Time{})
	c, ok := CodexChat(home, folder)
	if !ok || c.ID != "abc" || c.Title != "Signup button" || len(c.Asks) != 1 || c.Asks[0] != "add a signup button" || c.Reply != "Added the signup button." {
		t.Fatalf("got %+v %v", c, ok)
	}
	if _, ok := CodexChat(home, filepath.Join(folder, "none")); ok {
		t.Fatal("matched a folder with no chat")
	}
}

func TestCopilotReader(t *testing.T) {
	home := t.TempDir()
	folder := filepath.Join(t.TempDir(), "proj")
	ev := strings.Join([]string{
		`{"type":"session.start","data":{"context":{"cwd":"` + jsonPath(folder) + `"}}}`,
		`{"type":"user.message","data":{"content":"fix the login"}}`,
		`{"type":"assistant.message","data":{"content":"Fixed it."}}`,
		`{"type":"assistant.message","data":{"content":""}}`,
	}, "\n")
	write(t, filepath.Join(home, "session-state", "s1", "events.jsonl"), []byte(ev), time.Now())
	write(t, filepath.Join(home, "session-state", "s1", "workspace.yaml"), []byte("id: s1\nsummary_count: 0\nsummary: 'Login fix'\n"), time.Time{})
	write(t, filepath.Join(home, "session-state", "s2", "events.jsonl"), []byte(`{"type":"session.start","data":{"context":{"cwd":"elsewhere"}}}`), time.Now().Add(time.Hour))
	c, ok := CopilotChat(home, folder)
	if !ok || c.ID != "s1" || c.Title != "Login fix" || len(c.Asks) != 1 || c.Reply != "Fixed it." {
		t.Fatalf("got %+v %v", c, ok)
	}
}

func TestClaudeChat(t *testing.T) {
	p := tp(t)
	folder := `C:\code\app`
	f := filepath.Join(p.ClaudeMain, "projects", "C--code-app", "id1.jsonl")
	write(t, f, []byte(strings.Join([]string{
		`{"type":"user","message":{"content":"build the login page"}}`,
		`{"type":"user","isMeta":true,"message":{"content":"meta"}}`,
		`{"type":"user","message":{"content":"<command-name>x</command-name>"}}`,
		`{"type":"ai-title","aiTitle":"Login page"}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Started the login form."},{"type":"tool_use"}]}}`,
	}, "\n")), time.Time{})
	c, ok := ClaudeChat(p, folder, "id1")
	if !ok || c.Title != "Login page" || len(c.Asks) != 1 || c.Reply != "Started the login form." {
		t.Fatalf("got %+v", c)
	}
	if _, ok := ClaudeChat(p, folder, ""); ok {
		t.Fatal("empty id matched")
	}
}

var reWritten = regexp.MustCompile(`(?m)^Written: .*$`)

// The note must be byte-identical to the old agents.js output (timestamp masked).
func TestHandoffNoteGolden(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	js, _ := filepath.Abs(filepath.Join("..", "..", "agents.js"))
	if _, err := os.Stat(js); err != nil {
		t.Skip("old agents.js not present")
	}
	p := tp(t)
	folder := filepath.Join(p.UserHome, "proj")
	os.MkdirAll(folder, 0o755)
	git := func(a ...string) { c := exec.Command("git", a...); c.Dir = folder; c.Run() }
	git("init", "-q")
	git("config", "user.email", "t@t")
	git("config", "user.name", "t")
	os.WriteFile(filepath.Join(folder, "a.txt"), []byte("a\n"), 0o644)
	git("add", ".")
	git("commit", "-qm", "first")
	os.WriteFile(filepath.Join(folder, "a.txt"), []byte("b\n"), 0o644)
	os.WriteFile(filepath.Join(folder, "new.txt"), []byte("n\n"), 0o644)
	write(t, filepath.Join(p.ClaudeMain, "projects", regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(folder, "-"), "id1.jsonl"),
		[]byte(`{"type":"user","message":{"content":"build   the\nlogin page"}}`+"\n"+`{"type":"ai-title","aiTitle":"Login"}`+"\n"+`{"type":"assistant","message":{"content":"done"}}`), time.Time{})
	for _, tc := range [][]string{{"claude", "main", "id1", ""}, {"codex", "cx", "", filepath.Join(p.UserHome, ".codex")}} {
		cmd := exec.Command(node, js, "handoff", folder, tc[0], tc[1], dash(tc[2]), dash(tc[3]))
		cmd.Env = append(os.Environ(), "USERPROFILE="+p.UserHome, "HOME="+p.UserHome)
		jsPrompt, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		noteFile := strings.TrimSpace(strings.SplitN(string(jsPrompt), "first: ", 2)[1])
		jsNote, _ := os.ReadFile(noteFile)
		os.Remove(noteFile)
		prompt, err := Handoff(p, folder, tc[0], tc[1], tc[2], tc[3])
		if err != nil {
			t.Fatal(err)
		}
		goNote, _ := os.ReadFile(noteFile)
		if prompt != strings.TrimSpace(string(jsPrompt)) {
			t.Fatalf("prompt differs:\n%s\n%s", prompt, jsPrompt)
		}
		if a, b := reWritten.ReplaceAllString(string(jsNote), "W"), reWritten.ReplaceAllString(string(goNote), "W"); a != b {
			t.Fatalf("%s note differs:\n--- node\n%s\n--- go\n%s", tc[0], a, b)
		}
	}
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func TestHandoffFileNameUnicode(t *testing.T) {
	p := tp(t)
	folder := filepath.Join(p.UserHome, "O'Brien Ö", "proj")
	os.MkdirAll(folder, 0o755)
	prompt, err := Handoff(p, folder, "codex", "cx", "", "")
	if err != nil {
		t.Fatal(err)
	}
	f := strings.TrimSpace(strings.SplitN(prompt, "first: ", 2)[1])
	b, err := os.ReadFile(f)
	if err != nil || !strings.Contains(string(b), "No codex chat was found") {
		t.Fatalf("note %q: %v", f, err)
	}
}

func TestInstalledCache(t *testing.T) {
	p := tp(t)
	calls := 0
	old := lookPath
	lookPath = func(name string) (string, error) {
		calls++
		if name == "copilot" {
			return "", exec.ErrNotFound
		}
		return "/bin/" + name, nil
	}
	defer func() { lookPath = old }()
	if got := Installed(p, false); strings.Join(got, ",") != "claude,codex" {
		t.Fatalf("got %v", got)
	}
	n := calls
	if got := Installed(p, false); strings.Join(got, ",") != "claude,codex" || calls != n {
		t.Fatalf("cache not used: %d -> %d", n, calls)
	}
	Installed(p, true)
	if calls == n {
		t.Fatal("fresh lookup ignored")
	}
}

func TestLaunchArgs(t *testing.T) {
	cmd, env, args := Launch("codex", "", "o3", "high", "new", "hi there", "/home/u")
	if cmd != "codex" || env[0] != "CODEX_HOME" || env[1] != filepath.Join("/home/u", ".codex") ||
		strings.Join(args, "|") != `--model|o3|-c|model_reasoning_effort="high"|hi there` {
		t.Fatalf("%s %v %q", cmd, env, args)
	}
	_, _, args = Launch("copilot", "D:\\cp", "", "", "last", "", "/home/u")
	if strings.Join(args, "|") != "--continue" {
		t.Fatalf("%q", args)
	}
	_, _, args = Launch("copilot", "", "", "", "new", "go", "/home/u")
	if strings.Join(args, "|") != "-i|go" {
		t.Fatalf("%q", args)
	}
	_ = runtime.GOOS
}
