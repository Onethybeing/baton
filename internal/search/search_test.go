package search

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/paths"
)

func put(t *testing.T, f string, b []byte, mt time.Time) {
	os.MkdirAll(filepath.Dir(f), 0o755)
	os.WriteFile(f, b, 0o644)
	os.Chtimes(f, mt, mt)
}

func jp(s string) string { return strings.ReplaceAll(s, `\`, `\\`) }

func fixture(t *testing.T) (paths.Paths, string, string) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	cx := filepath.Join(uh, ".codex")
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "cx", Dir: cx, Agent: "codex"}, {Name: "cp", Dir: filepath.Join(uh, ".copilot"), Agent: "copilot"}})
	app, api := filepath.Join(uh, "app"), filepath.Join(uh, "api")
	now := time.Now()
	put(t, filepath.Join(claude.ProjectDir(p, app), "c1.jsonl"), []byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"fix the Login redirect bug"}}`+"\n"+`{"type":"ai-title","aiTitle":"Login redirect"}`), now.Add(-time.Hour))
	put(t, filepath.Join(claude.ProjectDir(p, app), "c2.jsonl"), []byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"write docs"}}`), now)
	enc, _ := zstd.NewWriter(nil)
	log := `{"type":"session_meta","payload":{"id":"x1","cwd":"` + jp(api) + `"}}` + "\n" +
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"add login rate limiting"}]}}}`
	put(t, filepath.Join(cx, "sessions", "2026", "12", "01", "rollout-2026-12-01T10-00-00-x1.jsonl.zst"), enc.EncodeAll([]byte(log), nil), now.Add(-2*time.Hour))
	put(t, filepath.Join(uh, ".copilot", "session-state", "s9", "events.jsonl"), []byte(`{"type":"session.start","data":{"context":{"cwd":"`+jp(api)+`"}}}`+"\n"+`{"type":"user.message","data":{"content":"unrelated"}}`), now)
	return p, app, api
}

func TestSearchAcrossTools(t *testing.T) {
	p, app, api := fixture(t)
	hits := Search(p, "LOGIN", 20)
	if len(hits) != 2 {
		t.Fatalf("got %d hits: %+v", len(hits), hits)
	}
	if hits[0].Agent != "claude" || hits[0].ID != "c1" || hits[0].Folder != app || hits[0].Title != "Login redirect" || !strings.Contains(hits[0].Snippet, "Login redirect bug") {
		t.Fatalf("claude hit %+v", hits[0])
	}
	if hits[1].Agent != "codex" || hits[1].Account != "cx" || hits[1].ID != "x1" || hits[1].Folder != api {
		t.Fatalf("codex hit %+v", hits[1])
	}
	if len(Search(p, "nothing-matches-this", 20)) != 0 {
		t.Fatal("false positive")
	}
	if len(Search(p, "login", 1)) != 1 {
		t.Fatal("limit ignored")
	}
}

func TestResumeCommand(t *testing.T) {
	h := Hit{Agent: "claude", ID: "c1", Folder: `C:\a b`}
	if got := h.Resume(); got != `cd "C:\a b"; baton --resume c1` {
		t.Fatalf("got %q", got)
	}
}

func TestSearchFindsGeminiChats(t *testing.T) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	home := filepath.Join(uh, ".gemini")
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "gm", Dir: home, Agent: "gemini"}})
	put(t, filepath.Join(home, "tmp", "abc123", "chats", "session-1.jsonl"),
		[]byte(`{"sessionId":"g7","projectHash":"abc123"}`+"\n"+`{"id":"1","type":"user","content":"tune the cache size"}`), time.Now())
	hits := Search(p, "cache", 10)
	if len(hits) != 1 || hits[0].Agent != "gemini" || hits[0].Account != "gm" || hits[0].ID != "g7" {
		t.Fatalf("got %+v", hits)
	}
}
