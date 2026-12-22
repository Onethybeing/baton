package search

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

func TestResolveTextFallbackUnbounded401ChatsAndFindStaysBounded(t *testing.T) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	if err := accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}}); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(uh, "app")
	projDir := claude.ProjectDir(p, app)
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	cwdJSON := jp(app)

	// 401 chats: #401 (newest, index 400) and #1 (oldest, index 0) both mention "shared-needle".
	// Chat #1 (oldest) also has a unique phrase "ancient-only-needle".
	for i := 0; i < 401; i++ {
		msg := fmt.Sprintf("filler chat %03d", i)
		switch i {
		case 0:
			msg = "shared-needle ancient-only-needle"
		case 400:
			msg = "shared-needle newest"
		}
		line := `{"type":"user","cwd":"` + cwdJSON + `","message":{"content":"` + msg + `"}}`
		put(t, filepath.Join(projDir, fmt.Sprintf("chat-%03d.jsonl", i)), []byte(line), base.Add(time.Duration(i)*time.Second))
	}

	// Resolve must scan past the newest 400 chats and reject ambiguity spanning chat-400 and chat-000.
	_, err := Resolve(p, "shared-needle")
	var amb *AmbiguousError
	if !errors.As(err, &amb) || amb.ExactID || len(amb.Hits) != 2 {
		t.Fatalf("want AmbiguousError with 2 hits across 401 chats, got %T %v", err, err)
	}
	if amb.Hits[0].ID != "chat-400" || amb.Hits[1].ID != "chat-000" {
		t.Fatalf("unexpected hit order: %+v", amb.Hits)
	}

	// Resolve must also find a unique chat older than the newest 400.
	h, err := Resolve(p, "ancient-only-needle")
	if err != nil || h.ID != "chat-000" {
		t.Fatalf("resolve 401st chat: h=%+v err=%v", h, err)
	}

	// Ordinary Find (Search) must preserve its bounded 400-per-source scan.
	if hits := Search(p, "shared-needle", 20); len(hits) != 1 || hits[0].ID != "chat-400" {
		t.Fatalf("expected Search to remain bounded at newest 400, got %+v", hits)
	}
	if hits := Search(p, "ancient-only-needle", 20); len(hits) != 0 {
		t.Fatalf("expected Search to omit 401st chat, got %+v", hits)
	}
}

func TestResolveExactIDAmbiguousWithCodexNonStandardFilename(t *testing.T) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	cx := filepath.Join(uh, ".codex")
	if err := accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "cx", Dir: cx, Agent: "codex"}}); err != nil {
		t.Fatal(err)
	}
	app, api := filepath.Join(uh, "app"), filepath.Join(uh, "api")
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	// Claude has exact ID "dup1" and another chat that only mentions "codex-only-id" in text.
	put(t, filepath.Join(claude.ProjectDir(p, app), "dup1.jsonl"),
		[]byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"claude copy"}}`+"\n"+`{"type":"ai-title","aiTitle":"Claude dup"}`),
		now)
	put(t, filepath.Join(claude.ProjectDir(p, app), "notes.jsonl"),
		[]byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"mention codex-only-id in text"}}`),
		now.Add(-time.Minute))

	// Codex has "dup1" in a non-standard filename that does NOT contain the ID.
	enc, _ := zstd.NewWriter(nil)
	codexDup := `{"type":"session_meta","payload":{"id":"dup1","cwd":"` + jp(api) + `"}}` + "\n" +
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"codex copy"}]}}}`
	put(t, filepath.Join(cx, "sessions", "2026", "12", "10", "rollout-2026-12-10.jsonl.zst"), enc.EncodeAll([]byte(codexDup), nil), now.Add(-2*time.Minute))
	put(t, filepath.Join(cx, "session_index.jsonl"), []byte(`{"id":"dup1","thread_name":"Codex dup"}`), now)

	// Codex also has "codex-only-id" in a non-standard filename with a different suffix.
	codexOnly := `{"type":"session_meta","payload":{"id":"codex-only-id","cwd":"` + jp(api) + `"}}` + "\n" +
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"unrelated"}]}}}`
	put(t, filepath.Join(cx, "sessions", "2026", "12", "09", "rollout-2026-12-09T10-00-00-renamed.jsonl"), []byte(codexOnly), now.Add(-3*time.Minute))

	// Duplicate exact ID across Claude + Codex non-standard filename must be refused as ambiguous (2 hits, no double-counting).
	_, err := Resolve(p, "dup1")
	var amb *AmbiguousError
	if !errors.As(err, &amb) || !amb.ExactID || len(amb.Hits) != 2 {
		t.Fatalf("want ExactID AmbiguousError with 2 hits, got %T %v", err, err)
	}
	if amb.Hits[0].Agent != "claude" || amb.Hits[0].Title != "Claude dup" || amb.Hits[1].Agent != "codex" || amb.Hits[1].Title != "Codex dup" || amb.Hits[1].Folder != api {
		t.Fatalf("unexpected ambiguous hits: %+v", amb.Hits)
	}

	// Exact ID in non-standard Codex filename must beat Claude text match and must not double-count.
	h, err := Resolve(p, "codex-only-id")
	if err != nil || h.Agent != "codex" || h.ID != "codex-only-id" {
		t.Fatalf("want exact codex hit over text match: h=%+v err=%v", h, err)
	}

	// Same-tool duplicate: standard filename + non-standard filename in Codex with same session_meta.id.
	codexDup2 := `{"type":"session_meta","payload":{"id":"same2","cwd":"` + jp(api) + `"}}`
	put(t, filepath.Join(cx, "sessions", "2026", "12", "10", "rollout-2026-12-10T10-00-00-same2.jsonl"), []byte(codexDup2), now)
	put(t, filepath.Join(cx, "sessions", "2026", "12", "08", "rollout-custom-copy.jsonl"), []byte(codexDup2), now.Add(-time.Hour))
	_, err = Resolve(p, "same2")
	var ambSame *AmbiguousError
	if !errors.As(err, &ambSame) || !ambSame.ExactID || len(ambSame.Hits) != 2 {
		t.Fatalf("want ExactID AmbiguousError with 2 codex hits, got %T %v", err, err)
	}

	// Cross-tool duplicate: Claude filename + Gemini sessionId (not in Gemini filename).
	gm := filepath.Join(uh, ".gemini")
	if err := accounts.Save(p, []accounts.Account{
		{Name: "main", Agent: "claude"},
		{Name: "cx", Dir: cx, Agent: "codex"},
		{Name: "gm", Dir: gm, Agent: "gemini"},
	}); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(claude.ProjectDir(p, app), "gdup.jsonl"),
		[]byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"claude gdup"}}`), now)
	put(t, filepath.Join(gm, "tmp", "proj-hash", "chats", "session-2026-12-10.jsonl"),
		[]byte(`{"sessionId":"gdup","projectHash":"proj-hash"}`+"\n"+`{"id":"1","type":"user","content":"gemini gdup"}`), now.Add(-time.Minute))
	_, err = Resolve(p, "gdup")
	var ambGm *AmbiguousError
	if !errors.As(err, &ambGm) || !ambGm.ExactID || len(ambGm.Hits) != 2 {
		t.Fatalf("want ExactID AmbiguousError across claude+gemini, got %T %v", err, err)
	}
}

func installFakeOpenCodeCmd(t *testing.T, scriptUnix, scriptWin string) string {
	t.Helper()
	bin := t.TempDir()
	if runtime.GOOS == "windows" {
		put(t, filepath.Join(bin, "opencode.cmd"), []byte(scriptWin), time.Time{})
	} else {
		p := filepath.Join(bin, "opencode")
		put(t, p, []byte(scriptUnix), time.Time{})
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return bin
}

func TestResolveOpenCodeErrorsAndUnboundedList(t *testing.T) {
	setup := func(t *testing.T) (paths.Paths, string) {
		t.Helper()
		uh := t.TempDir()
		p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
		oc := filepath.Join(uh, ".opencode-oc", "opencode")
		if err := accounts.Save(p, []accounts.Account{
			{Name: "main", Agent: "claude"},
			{Name: "oc", Dir: oc, Agent: "opencode"},
		}); err != nil {
			t.Fatal(err)
		}
		app := filepath.Join(uh, "app")
		put(t, filepath.Join(claude.ProjectDir(p, app), "c1.jsonl"),
			[]byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"claude login fix"}}`+"\n"+`{"type":"ai-title","aiTitle":"Claude Login"}`),
			time.Now())
		return p, app
	}

	t.Run("command failure is propagated and never exports another source", func(t *testing.T) {
		p, _ := setup(t)
		installFakeOpenCodeCmd(t,
			"#!/bin/sh\necho 'database is locked' >&2\nexit 1\n",
			"@echo off\r\necho database is locked 1>&2\r\nexit /b 1\r\n",
		)
		if _, err := Resolve(p, "c1"); err == nil || errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "opencode") {
			t.Fatalf("expected opencode error on exact ID, got %v", err)
		}
		if _, err := Resolve(p, "claude login fix"); err == nil || errors.Is(err, ErrNotFound) {
			t.Fatalf("expected opencode error on text query, got %v", err)
		}
		// Ordinary Find still tolerates OpenCode failure and returns Claude match.
		if hits := Search(p, "claude login fix", 10); len(hits) != 1 || hits[0].ID != "c1" {
			t.Fatalf("Search should preserve fault-tolerant find behavior, got %+v", hits)
		}
	})

	t.Run("invalid or truncated json or null or missing id fails resolve", func(t *testing.T) {
		cases := []struct {
			name string
			body string
		}{
			{"invalid json", "not-json"},
			{"truncated json", `[{"id":"ses_1","title":"Half`},
			{"json null", `null`},
			{"entry missing id", `[{"title":"Missing ID","updated":100,"directory":"/proj"}]`},
			{"null element", `[null]`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				p, _ := setup(t)
				dataFile := filepath.Join(t.TempDir(), "list.json")
				put(t, dataFile, []byte(tc.body), time.Time{})
				t.Setenv("FAKE_OC_OUT", dataFile)
				installFakeOpenCodeCmd(t,
					"#!/bin/sh\ncat \"$FAKE_OC_OUT\"\n",
					"@echo off\r\ntype \"%FAKE_OC_OUT%\"\r\n",
				)
				if _, err := Resolve(p, "c1"); err == nil || errors.Is(err, ErrNotFound) {
					t.Fatalf("%s: expected error, got %v", tc.name, err)
				}
			})
		}
	})

	t.Run("configured opencode with missing binary fails resolve but ordinary find works", func(t *testing.T) {
		p, _ := setup(t)
		t.Setenv("PATH", t.TempDir())
		if _, err := Resolve(p, "c1"); err == nil || errors.Is(err, ErrNotFound) {
			t.Fatalf("expected error when configured opencode binary is missing, got %v", err)
		}
		if hits := Search(p, "claude login fix", 10); len(hits) != 1 || hits[0].ID != "c1" {
			t.Fatalf("Search should still work without opencode binary, got %+v", hits)
		}
	})

	t.Run("unbounded 401 opencode sessions for resolve and bounded -n 400 for search", func(t *testing.T) {
		p, app := setup(t)
		dir := t.TempDir()
		all := make([]map[string]any, 401)
		for i := 0; i < 401; i++ {
			title := fmt.Sprintf("Session %03d", i)
			switch i {
			case 0:
				title = "oc-shared-topic newest"
			case 400:
				title = "oc-shared-topic oldest-only"
			}
			all[i] = map[string]any{
				"id":        fmt.Sprintf("ses_%03d", i),
				"title":     title,
				"updated":   int64(10000 - i),
				"directory": app,
			}
		}
		allBytes, _ := json.Marshal(all)
		capBytes, _ := json.Marshal(all[:400])
		put(t, filepath.Join(dir, "all.json"), allBytes, time.Time{})
		put(t, filepath.Join(dir, "cap.json"), capBytes, time.Time{})
		logFile := filepath.Join(dir, "calls.log")
		t.Setenv("FAKE_OC_DIR", dir)
		t.Setenv("FAKE_OC_LOG", logFile)

		// The Windows launcher quotes each argument. Compare the flag and
		// limit individually, without the surrounding cmd.exe quotes.
		installFakeOpenCodeCmd(t,
			"#!/bin/sh\n"+
				"printf '%s\\n' \"$*\" >> \"$FAKE_OC_LOG\"\n"+
				"if [ \"$5\" = -n ] && [ \"$6\" = 400 ]; then\n"+
				"  cat \"$FAKE_OC_DIR/cap.json\"\n"+
				"else\n"+
				"  cat \"$FAKE_OC_DIR/all.json\"\n"+
				"fi\n",
			"@echo off\r\n"+
				"echo %~1 %~2 %~3 %~4 %~5 %~6 %~7 >>\"%FAKE_OC_LOG%\"\r\n"+
				"if \"%~5 %~6\"==\"-n 400\" (type \"%FAKE_OC_DIR%\\cap.json\") else (type \"%FAKE_OC_DIR%\\all.json\")\r\n",
		)

		// Resolve must omit -n, see both ses_000 and ses_400, and call `session list` only once.
		_, err := Resolve(p, "oc-shared-topic")
		var amb *AmbiguousError
		if !errors.As(err, &amb) || amb.ExactID || len(amb.Hits) != 2 {
			t.Fatalf("want AmbiguousError with 2 opencode hits across 401 sessions, got %T %v", err, err)
		}
		if amb.Hits[0].ID != "ses_000" || amb.Hits[1].ID != "ses_400" {
			t.Fatalf("unexpected opencode hits: %+v", amb.Hits)
		}
		logBytes, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(logBytes)), "\n")
		if len(lines) != 1 || strings.Contains(lines[0], " -n ") {
			t.Fatalf("expected 1 unbounded opencode list call, got %q", lines)
		}

		// Exact ID at position 401 succeeds.
		h, err := Resolve(p, "ses_400")
		if err != nil || h.Agent != "opencode" || h.ID != "ses_400" {
			t.Fatalf("resolve ses_400: h=%+v err=%v", h, err)
		}

		// Ordinary Search (Find) keeps passing -n 400.
		if hits := Search(p, "oc-shared-topic", 20); len(hits) != 1 || hits[0].ID != "ses_000" {
			t.Fatalf("expected Search to stay bounded at 400, got %+v", hits)
		}
	})

	t.Run("healthy empty opencode list preserves ErrNotFound and other tool matches", func(t *testing.T) {
		p, _ := setup(t)
		installFakeOpenCodeCmd(t,
			"#!/bin/sh\nprintf '[]\\n'\n",
			"@echo off\r\necho []\r\n",
		)
		h, err := Resolve(p, "c1")
		if err != nil || h.ID != "c1" {
			t.Fatalf("resolve c1 with empty opencode: h=%+v err=%v", h, err)
		}
		if _, err := Resolve(p, "no-such-chat"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("want ErrNotFound, got %v", err)
		}
	})

	t.Run("unconfigured opencode does not require opencode binary on PATH", func(t *testing.T) {
		uh := t.TempDir()
		p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
		if err := accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}}); err != nil {
			t.Fatal(err)
		}
		app := filepath.Join(uh, "app")
		put(t, filepath.Join(claude.ProjectDir(p, app), "c1.jsonl"),
			[]byte(`{"type":"user","cwd":"`+jp(app)+`","message":{"content":"only claude"}}`), time.Now())
		t.Setenv("PATH", t.TempDir())
		h, err := Resolve(p, "c1")
		if err != nil || h.ID != "c1" {
			t.Fatalf("resolve c1 without opencode account: h=%+v err=%v", h, err)
		}
		if _, err := Resolve(p, "no-such-chat"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("want ErrNotFound without opencode account, got %v", err)
		}
	})
}
