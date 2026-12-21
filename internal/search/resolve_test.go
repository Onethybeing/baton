package search

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/paths"
)

func TestResolveExactIDAndUniqueSearch(t *testing.T) {
	p, app, api := fixture(t)

	// Exact Claude ID
	h, err := Resolve(p, "c1")
	if err != nil {
		t.Fatalf("resolve c1: %v", err)
	}
	if h.Agent != "claude" || h.ID != "c1" || h.Path == "" {
		t.Fatalf("got %+v", h)
	}

	// Exact Codex ID (zst)
	h, err = Resolve(p, "x1")
	if err != nil {
		t.Fatalf("resolve x1: %v", err)
	}
	if h.Agent != "codex" || h.Account != "cx" || h.ID != "x1" || h.Folder != api || h.Path == "" {
		t.Fatalf("got %+v", h)
	}

	// Exact Copilot ID
	h, err = Resolve(p, "s9")
	if err != nil {
		t.Fatalf("resolve s9: %v", err)
	}
	if h.Agent != "copilot" || h.Account != "cp" || h.ID != "s9" || h.Path == "" {
		t.Fatalf("got %+v", h)
	}

	// Unique search text
	h, err = Resolve(p, "rate limiting")
	if err != nil {
		t.Fatalf("resolve unique text: %v", err)
	}
	if h.Agent != "codex" || h.ID != "x1" || h.Folder != api {
		t.Fatalf("got %+v", h)
	}

	// Unique Claude search text
	h, err = Resolve(p, "write docs")
	if err != nil {
		t.Fatalf("resolve write docs: %v", err)
	}
	if h.Agent != "claude" || h.ID != "c2" || h.Folder != app {
		t.Fatalf("got %+v", h)
	}
}

func TestResolveMissingAndAmbiguousMatchesDeterministic(t *testing.T) {
	p, _, _ := fixture(t)

	// Missing match
	if _, err := Resolve(p, "does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}

	// Ambiguous text match ("login" matches both c1 and x1)
	_, err := Resolve(p, "login")
	var amb *AmbiguousError
	if !errors.As(err, &amb) || amb.ExactID || len(amb.Hits) != 2 {
		t.Fatalf("want AmbiguousError with 2 hits, got %T %v", err, err)
	}
	if amb.Hits[0].ID != "c1" || amb.Hits[1].ID != "x1" {
		t.Fatalf("unexpected hit order: %+v", amb.Hits)
	}

	// Identical timestamps still resolve in deterministic order across runs
	uh := t.TempDir()
	p2 := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	accounts.Save(p2, []accounts.Account{{Name: "main", Agent: "claude"}})
	app := filepath.Join(uh, "app")
	ts := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	put(t, filepath.Join(claude.ProjectDir(p2, app), "b-chat.jsonl"), []byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"shared topic"}}`), ts)
	put(t, filepath.Join(claude.ProjectDir(p2, app), "a-chat.jsonl"), []byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"shared topic"}}`), ts)

	_, err = Resolve(p2, "shared topic")
	var amb2 *AmbiguousError
	if !errors.As(err, &amb2) || len(amb2.Hits) != 2 {
		t.Fatalf("want 2 ambiguous hits, got %v", err)
	}
	if amb2.Hits[0].ID != "a-chat" || amb2.Hits[1].ID != "b-chat" {
		t.Fatalf("want deterministic ID tie-breaker (a-chat before b-chat), got %+v", amb2.Hits)
	}
}

func TestResolveAmbiguousExactIDAcrossTools(t *testing.T) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	cp := filepath.Join(uh, ".copilot")
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "cp", Dir: cp, Agent: "copilot"}})
	app := filepath.Join(uh, "app")
	now := time.Now()
	put(t, filepath.Join(claude.ProjectDir(p, app), "dup1.jsonl"), []byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"claude copy"}}`+"\n"+`{"type":"ai-title","aiTitle":"Claude dup"}`), now)
	put(t, filepath.Join(cp, "session-state", "dup1", "events.jsonl"), []byte(`{"type":"session.start","data":{"context":{"cwd":"`+jp(app)+`"}}}`+"\n"+`{"type":"user.message","data":{"content":"copilot copy"}}`), now.Add(-time.Minute))

	_, err := Resolve(p, "dup1")
	var amb *AmbiguousError
	if !errors.As(err, &amb) || !amb.ExactID || len(amb.Hits) != 2 {
		t.Fatalf("want ExactID AmbiguousError with 2 hits, got %T %v", err, err)
	}
	if amb.Hits[0].Title != "Claude dup" || amb.Hits[0].Folder != app || amb.Hits[1].Folder != app {
		t.Fatalf("ambiguous exact-ID hits should include metadata: %+v", amb.Hits)
	}
}

func TestResolveExactIDBeatsTextMatchAndSupportsSeparateClaudeAccount(t *testing.T) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	workDir := filepath.Join(uh, ".claude-work")
	accounts.Save(p, []accounts.Account{
		{Name: "main", Agent: "claude"},
		{Name: "work", Dir: workDir, Agent: "claude", Separate: true},
	})
	app := filepath.Join(uh, "app")
	workPaths := paths.Paths{BatonHome: p.BatonHome, UserHome: uh, ClaudeMain: workDir}
	now := time.Now()
	// main has a chat mentioning "w1" in text; separate work account has chat with exact ID "w1"
	put(t, filepath.Join(claude.ProjectDir(p, app), "other.jsonl"), []byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"see chat w1 for details"}}`), now)
	put(t, filepath.Join(claude.ProjectDir(workPaths, app), "w1.jsonl"), []byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"work secret task"}}`+"\n"+`{"type":"ai-title","aiTitle":"Work task"}`), now.Add(-time.Hour))

	h, err := Resolve(p, "w1")
	if err != nil {
		t.Fatalf("resolve w1: %v", err)
	}
	if h.Agent != "claude" || h.Account != "work" || h.ID != "w1" {
		t.Fatalf("expected separate work account chat w1, got %+v", h)
	}

	// Search text also finds separate Claude account chat
	h2, err := Resolve(p, "work secret task")
	if err != nil || h2.Account != "work" || h2.ID != "w1" {
		t.Fatalf("search separate claude account: h=%+v err=%v", h2, err)
	}
}

func TestResolveCodexWithoutIDInFilenameFallback(t *testing.T) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	cx := filepath.Join(uh, ".codex")
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "cx", Dir: cx, Agent: "codex"}})
	api := filepath.Join(uh, "api")
	enc, _ := zstd.NewWriter(nil)
	log := `{"type":"session_meta","payload":{"id":"custom-codex-id","cwd":"` + jp(api) + `"}}` + "\n" +
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"deploy service"}]}}}`
	// filename intentionally omits the id
	put(t, filepath.Join(cx, "sessions", "2026", "12", "01", "rollout-2026-12-01.jsonl.zst"), enc.EncodeAll([]byte(log), nil), time.Now())

	h, err := Resolve(p, "custom-codex-id")
	if err != nil || h.Agent != "codex" || h.ID != "custom-codex-id" {
		t.Fatalf("fallback exact ID in codex: h=%+v err=%v", h, err)
	}
}

func TestResolveFailsOnUnreadableAccountsFile(t *testing.T) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	if err := os.MkdirAll(filepath.Join(p.BatonHome, "accounts.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(p, "anything"); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("expected accounts load error, got %v", err)
	}
}
