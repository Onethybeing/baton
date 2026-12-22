package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/Onethybeing/baton/internal/ledger"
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
	if got := Installed(p, false); strings.Join(got, ",") != "claude,codex,gemini,opencode" {
		t.Fatalf("got %v", got)
	}
	n := calls
	if got := Installed(p, false); strings.Join(got, ",") != "claude,codex,gemini,opencode" || calls != n {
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

func TestSamePathThroughSymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks not available: ", err)
	}
	if !samePath(link, real) {
		t.Fatal("a folder and a symlink to it should match (macOS: /var -> /private/var)")
	}
}

func TestLaunchArgsGemini(t *testing.T) {
	home := filepath.Join("/u", ".gemini-work", ".gemini")
	cmd, env, args := Launch("gemini", home, "flash", "high", "new", "go on", "/u")
	if cmd != "gemini" || env[0] != "GEMINI_CLI_HOME" || env[1] != filepath.Join("/u", ".gemini-work") || strings.Join(args, "|") != "-m|flash|-i|go on" {
		t.Fatalf("%s %v %q", cmd, env, args) // effort is ignored: Gemini CLI has no effort flag
	}
	_, env, args = Launch("gemini", "", "", "", "last", "", "/u")
	if env[1] != filepath.Clean("/u") || strings.Join(args, "|") != "-r|latest" {
		t.Fatalf("default account: %v %q", env, args)
	}
}

func geminiFixture(t *testing.T, home, folder string) {
	sum := sha256.Sum256([]byte(folder))
	dir := filepath.Join(home, "tmp", hex.EncodeToString(sum[:]), "chats")
	write(t, filepath.Join(dir, "session-2026-12-03T10-00-abc.jsonl"), []byte(strings.Join([]string{
		`{"sessionId":"g1","projectHash":"x","startTime":"2026-12-03T10:00:00Z","lastUpdated":"2026-12-03T10:05:00Z"}`,
		`{"id":"m1","timestamp":"t","type":"user","content":[{"text":"add a dark mode toggle"}]}`,
		`{"id":"m2","timestamp":"t","type":"gemini","content":"Added the toggle."}`,
		`{"$set":{"summary":"Dark mode toggle"}}`,
	}, "\n")), time.Now())
	write(t, filepath.Join(dir, "session-2026-12-01T09-00-old.json"), []byte(`{"sessionId":"g0","projectHash":"x","summary":"Old","messages":[{"id":"a","type":"user","content":"older request"}]}`), time.Now().Add(-time.Hour))
}

func TestGeminiReader(t *testing.T) {
	home := t.TempDir()
	folder := filepath.Join(t.TempDir(), "proj")
	geminiFixture(t, home, folder)
	c, ok := GeminiChat(home, folder)
	if !ok || c.ID != "g1" || c.Title != "Dark mode toggle" || len(c.Asks) != 1 || c.Asks[0] != "add a dark mode toggle" || c.Reply != "Added the toggle." {
		t.Fatalf("got %+v %v", c, ok)
	}
	all := GeminiChats(home, 10)
	if len(all) != 2 || all[1].ID != "g0" || all[1].Asks[0] != "older request" {
		t.Fatalf("all %+v", all)
	}
	if _, ok := GeminiChat(home, filepath.Join(folder, "other")); ok {
		t.Fatal("matched another folder")
	}
}

func TestGeminiRewindPatchAndSet(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "session-x.jsonl")
	write(t, f, []byte(strings.Join([]string{
		`{"sessionId":"g2","projectHash":"x"}`,
		`{"id":"m1","type":"user","content":"first"}`,
		`{"id":"m2","type":"gemini","content":"reply one"}`,
		`{"id":"m3","type":"user","content":"rewound away"}`,
		`{"$rewindTo":"m3"}`,
		`{"id":"m4","type":"user","content":"third"}`,
		`{"$patch":{"id":"m4","content":"third edited"}}`,
		`{"$patch":{"removeIds":["m2"]}}`,
	}, "\n")), time.Now())
	c, ok := parseGemini(f)
	if !ok || strings.Join(c.Asks, "|") != "first|third edited" || c.Reply != "" {
		t.Fatalf("got %+v", c)
	}
	write(t, f, []byte(`{"sessionId":"g3","projectHash":"x"}`+"\n"+`{"id":"a","type":"user","content":"old"}`+"\n"+`{"$set":{"messages":[{"id":"b","type":"user","content":"only this"}]}}`), time.Now())
	if c, _ := parseGemini(f); strings.Join(c.Asks, "|") != "only this" {
		t.Fatalf("$set messages: %+v", c)
	}
}

func TestGeminiProjectRegistry(t *testing.T) {
	home := t.TempDir()
	folder := filepath.Join(t.TempDir(), "proj")
	key, _ := filepath.Abs(folder)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	reg, _ := json.Marshal(map[string]any{"projects": map[string]string{key: "proj-1"}})
	write(t, filepath.Join(home, "projects.json"), reg, time.Time{})
	write(t, filepath.Join(home, "tmp", "proj-1", "chats", "session-1.jsonl"), []byte(`{"sessionId":"g9","projectHash":"x"}`+"\n"+`{"id":"1","type":"user","content":"from the registry"}`), time.Now())
	c, ok := GeminiChat(home, folder)
	if !ok || c.ID != "g9" {
		t.Fatalf("registry lookup: %+v %v", c, ok)
	}
	all := GeminiChats(home, 5)
	if len(all) != 1 || !samePath(all[0].Folder, folder) {
		t.Fatalf("folder from the registry: %+v", all)
	}
}

func TestLaunchArgsOpenCode(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	cmd, env, args := Launch("opencode", "", "some/model", "high", "new", "go on", "/u")
	if cmd != "opencode" || env[0] != "XDG_DATA_HOME" || env[1] != filepath.Join("/u", ".local", "share") || strings.Join(args, "|") != "--prompt|go on" {
		t.Fatalf("default: %s %v %q (model and effort have no TUI flag)", cmd, env, args)
	}
	extra := filepath.Join("/u", ".opencode-w", "opencode")
	_, env, args = Launch("opencode", extra, "", "", "last", "", "/u")
	if env[1] != filepath.Join("/u", ".opencode-w") || strings.Join(args, "|") != "-c|--standalone" {
		t.Fatalf("extra account needs its own server: %v %q", env, args)
	}
}

func TestOpenCodeReader(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "shop")
	other := filepath.Join(t.TempDir(), "other")
	var calls [][]string
	openCodeRun = func(dataHome, dir string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{dataHome, dir}, args...))
		if args[1] == "list" {
			b, _ := json.Marshal([]map[string]any{
				{"id": "ses_new", "title": "Other folder", "updated": 300, "directory": other},
				{"id": "ses_b", "title": "Login page", "updated": 200, "directory": folder},
				{"id": "ses_a", "title": "Old", "updated": 100, "directory": folder},
			})
			return b, nil
		}
		return []byte(`{"info":{"id":"ses_b","title":"Login page"},"messages":[
			{"id":"1","type":"user","text":"build the login page"},
			{"id":"2","type":"assistant","content":[{"type":"text","text":"Added the form."}]},
			{"id":"3","type":"idle"}]}`), nil
	}
	defer func() { openCodeRun = runOpenCode }()
	home := filepath.Join("/u", ".opencode-w", "opencode")
	c, ok := OpenCodeChat(home, folder)
	if !ok || c.ID != "ses_b" || c.Title != "Login page" || len(c.Asks) != 1 || c.Asks[0] != "build the login page" || c.Reply != "Added the form." {
		t.Fatalf("got %+v %v", c, ok)
	}
	if calls[0][0] != filepath.Join("/u", ".opencode-w") || calls[0][1] != folder || !strings.Contains(strings.Join(calls[0], " "), "--standalone") {
		t.Fatalf("reads must use the account's data folder and a private server: %q", calls[0])
	}
	all := OpenCodeChats(home, 10)
	if len(all) != 3 || all[0].ID != "ses_new" || all[1].Folder != folder || all[1].Title != "Login page" {
		t.Fatalf("all %+v", all)
	}
}

func TestOpenCodeHonorsXDGDataHome(t *testing.T) {
	xdg := filepath.Join(t.TempDir(), "xdg")
	t.Setenv("XDG_DATA_HOME", xdg)
	if DefaultHome("opencode", "/u") != filepath.Join(xdg, "opencode") {
		t.Fatalf("default home %s", DefaultHome("opencode", "/u"))
	}
	_, env, args := Launch("opencode", "", "", "", "last", "", "/u")
	if env[1] != xdg || strings.Join(args, "|") != "-c" {
		t.Fatalf("the user's own XDG_DATA_HOME is the default account: %v %q", env, args)
	}
}

func TestHandoffCarriesProjectContext(t *testing.T) {
	p := tp(t)
	folder := filepath.Join(p.UserHome, "proj")
	os.MkdirAll(folder, 0o755)
	ledger.Add(p, folder, "decision", "keep the API in Go", "you", time.Now())
	first, _ := Handoff(p, folder, "codex", "cx", "", "")
	second, _ := Handoff(p, folder, "gemini", "gm", "", "")
	if first != second {
		t.Fatalf("same note file expected: %q %q", first, second)
	}
	b, _ := os.ReadFile(strings.TrimSpace(strings.SplitN(second, "first: ", 2)[1]))
	note := string(b)
	for _, want := range []string{"## Project context", "keep the API in Go", "codex (cx)", "gemini (gm)", "baton note"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note misses %q:\n%s", want, note)
		}
	}
}

func TestHandoffPutsWhatMattersFirstAndLast(t *testing.T) {
	p := tp(t)
	folder := filepath.Join(p.UserHome, "proj")
	os.MkdirAll(folder, 0o755)
	ledger.Add(p, folder, "todo", "add pagination", "you", time.Now())
	prompt, _ := Handoff(p, folder, "codex", "cx", "", "")
	b, _ := os.ReadFile(strings.TrimSpace(strings.SplitN(prompt, "first: ", 2)[1]))
	note := string(b)
	top, context, end := strings.Index(note, "## Where things stand"), strings.Index(note, "## Project context"), strings.LastIndex(note, "## Before you start")
	if top < 0 || end < 0 || !(top < context && context < end) {
		t.Fatalf("want summary first, context in the middle, recap last:\n%s", note)
	}
	if !strings.Contains(note[top:context], "1 open todo") || !strings.Contains(note[end:], "add pagination") {
		t.Fatalf("summary or recap misses the open todo:\n%s", note)
	}
}

func TestChatsUnboundedWhenLimitNonPositive(t *testing.T) {
	now := time.Now()

	// Claude: 3 chats, limit 2 caps at 2, limit 0 returns all 3.
	p := tp(t)
	for i, id := range []string{"c1", "c2", "c3"} {
		write(t, filepath.Join(p.ClaudeMain, "projects", "app", id+".jsonl"),
			[]byte(`{"type":"user","cwd":"/app","message":{"content":"ask `+id+`"}}`),
			now.Add(time.Duration(i)*time.Minute))
	}
	if got := ClaudeChats(p, 2); len(got) != 2 {
		t.Fatalf("ClaudeChats(2): got %d", len(got))
	}
	if got := ClaudeChats(p, 0); len(got) != 3 {
		t.Fatalf("ClaudeChats(0): got %d, want 3", len(got))
	}

	// Codex: 3 chats, limit 2 caps at 2, limit 0 returns all 3.
	cx := t.TempDir()
	for i, id := range []string{"x1", "x2", "x3"} {
		write(t, filepath.Join(cx, "sessions", "2026", "12", "01", "rollout-2026-12-01T10-0"+string(rune('0'+i))+"-00-"+id+".jsonl"),
			[]byte(`{"type":"session_meta","payload":{"id":"`+id+`","cwd":"/api"}}`+"\n"+
				`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"ask `+id+`"}]}}}`),
			now.Add(time.Duration(i)*time.Minute))
	}
	if got := CodexChats(cx, 2); len(got) != 2 {
		t.Fatalf("CodexChats(2): got %d", len(got))
	}
	if got := CodexChats(cx, 0); len(got) != 3 {
		t.Fatalf("CodexChats(0): got %d, want 3", len(got))
	}

	// Copilot: 3 chats, limit 2 caps at 2, limit 0 returns all 3.
	cp := t.TempDir()
	for i, id := range []string{"s1", "s2", "s3"} {
		write(t, filepath.Join(cp, "session-state", id, "events.jsonl"),
			[]byte(`{"type":"session.start","data":{"context":{"cwd":"/web"}}}`+"\n"+`{"type":"user.message","data":{"content":"ask `+id+`"}}`),
			now.Add(time.Duration(i)*time.Minute))
	}
	if got := CopilotChats(cp, 2); len(got) != 2 {
		t.Fatalf("CopilotChats(2): got %d", len(got))
	}
	if got := CopilotChats(cp, 0); len(got) != 3 {
		t.Fatalf("CopilotChats(0): got %d, want 3", len(got))
	}

	// Gemini: 3 chats, limit 2 caps at 2, limit 0 returns all 3.
	gm := t.TempDir()
	for i, id := range []string{"g1", "g2", "g3"} {
		write(t, filepath.Join(gm, "tmp", "p1", "chats", "session-"+id+".jsonl"),
			[]byte(`{"sessionId":"`+id+`","projectHash":"p1"}`+"\n"+`{"id":"1","type":"user","content":"ask `+id+`"}`),
			now.Add(time.Duration(i)*time.Minute))
	}
	if got := GeminiChats(gm, 2); len(got) != 2 {
		t.Fatalf("GeminiChats(2): got %d", len(got))
	}
	if got := GeminiChats(gm, 0); len(got) != 3 {
		t.Fatalf("GeminiChats(0): got %d, want 3", len(got))
	}

	// OpenCode: limit 2 passes -n 2; limit 0 omits -n.
	var seenArgs [][]string
	old := openCodeRun
	openCodeRun = func(dataHome, dir string, args ...string) ([]byte, error) {
		seenArgs = append(seenArgs, append([]string{}, args...))
		return []byte(`[{"id":"o1","title":"One","updated":100,"directory":"/app"}]`), nil
	}
	defer func() { openCodeRun = old }()
	home := filepath.Join(t.TempDir(), ".opencode", "opencode")
	if got := OpenCodeChats(home, 2); len(got) != 1 {
		t.Fatalf("OpenCodeChats(2): %+v", got)
	}
	if got := OpenCodeChats(home, 0); len(got) != 1 {
		t.Fatalf("OpenCodeChats(0): %+v", got)
	}
	if !strings.Contains(strings.Join(seenArgs[0], " "), "-n 2") {
		t.Fatalf("bounded OpenCodeChats must pass -n 2, got %q", seenArgs[0])
	}
	if strings.Contains(strings.Join(seenArgs[1], " "), "-n") {
		t.Fatalf("unbounded OpenCodeChats must omit -n, got %q", seenArgs[1])
	}
}

func TestListOpenCodeChatsErrorsTimeoutAndIncomplete(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".opencode", "opencode")

	t.Run("bounded limit hit is rejected as potentially incomplete", func(t *testing.T) {
		old := openCodeRun
		openCodeRun = func(dataHome, dir string, args ...string) ([]byte, error) {
			return []byte(`[{"id":"o1","title":"One","updated":200,"directory":"/app"},{"id":"o2","title":"Two","updated":100,"directory":"/app"}]`), nil
		}
		t.Cleanup(func() { openCodeRun = old })

		if _, err := ListOpenCodeChats(home, 2); err == nil || !strings.Contains(err.Error(), "incomplete") {
			t.Fatalf("expected incomplete list error when hitting positive limit, got %v", err)
		}
		// Unbounded (limit 0) accepts the full list cleanly.
		if got, err := ListOpenCodeChats(home, 0); err != nil || len(got) != 2 {
			t.Fatalf("ListOpenCodeChats(0): got=%+v err=%v", got, err)
		}
		// Ordinary OpenCodeChats (used by Find) still allows len == limit.
		if got := OpenCodeChats(home, 2); len(got) != 2 {
			t.Fatalf("OpenCodeChats(2): got %d", len(got))
		}
	})

	t.Run("fake opencode timeout surfaces DeadlineExceeded while OpenCodeChats returns nil", func(t *testing.T) {
		old := openCodeRun
		openCodeRun = func(dataHome, dir string, args ...string) ([]byte, error) {
			return nil, context.DeadlineExceeded
		}
		t.Cleanup(func() { openCodeRun = old })

		if _, err := ListOpenCodeChats(home, 0); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected DeadlineExceeded on timeout, got %v", err)
		}
		if got := OpenCodeChats(home, 10); len(got) != 0 {
			t.Fatalf("expected OpenCodeChats to return nil on timeout, got %+v", got)
		}
	})

	t.Run("missing opencode binary wraps exec.ErrNotFound", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if _, err := ListOpenCodeChats(home, 0); !errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("expected exec.ErrNotFound, got %v", err)
		}
	})
}
