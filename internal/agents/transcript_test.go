package agents

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

func assertNoLeak(t *testing.T, md string, forbidden ...string) {
	t.Helper()
	for _, secret := range forbidden {
		if strings.Contains(md, secret) {
			t.Errorf("exported markdown leaked %q:\n%s", secret, md)
		}
	}
}

func TestReadTranscriptClaude(t *testing.T) {
	p := tp(t)
	folder := filepath.Join(p.UserHome, "app")
	f := filepath.Join(p.ClaudeMain, "projects", "app", "c1.jsonl")
	write(t, f, []byte(strings.Join([]string{
		`{"type":"user","cwd":"` + jsonPath(folder) + `","message":{"content":[{"type":"text","text":"<system-reminder>INTERNAL_REMINDER</system-reminder>"},{"type":"text","text":"fix the login redirect"}]}}`,
		`{"type":"user","isMeta":true,"message":{"content":"META_SECRET_SHOULD_HIDE"}}`,
		`{"type":"user","message":{"content":"<command-name>/clear</command-name>"}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"PRIVATE_CLAUDE_THINKING"},{"type":"redacted_thinking","data":"REDACTED_BLOB"},{"type":"text","text":"I will inspect the auth handler."},{"type":"tool_use","id":"tu1","name":"Read","input":{"file_path":"/secret/auth.go","token":"ARG_SECRET_1"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":"OUTPUT_SECRET_1"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tu2","name":"Read","input":{"file_path":"/secret/test.go"}},{"type":"tool_use","id":"tu3","name":"Edit","input":{"new_string":"ARG_SECRET_2"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu2","content":"OUTPUT_SECRET_2"},{"type":"tool_result","tool_use_id":"tu3","content":"ok"}]}}`,
		`{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"SIDECHAIN_INTERNAL"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Fixed the redirect check."}]}}`,
		`{"type":"ai-title","aiTitle":"Login redirect"}`,
	}, "\n")), time.Time{})

	tr, err := ReadTranscript(ChatRef{Agent: "claude", ID: "c1", Path: f})
	if err != nil {
		t.Fatal(err)
	}
	if tr.Title != "Login redirect" || tr.Folder != folder || tr.ID != "c1" {
		t.Fatalf("metadata: %+v", tr)
	}
	if len(tr.Turns) != 2 || tr.Turns[0].Role != "user" || tr.Turns[1].Role != "assistant" {
		t.Fatalf("turns: %+v", tr.Turns)
	}
	md := tr.Markdown()
	for _, want := range []string{
		"# Login redirect\n",
		"- Tool: claude\n",
		"- Session: c1\n",
		"## User\n\nfix the login redirect\n",
		"## Assistant\n\nI will inspect the auth handler.\n\n> Tools: `Read` (x2), `Edit`\n\nFixed the redirect check.\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
	assertNoLeak(t, md,
		folder,
		"INTERNAL_REMINDER",
		"META_SECRET_SHOULD_HIDE",
		"<command-name>",
		"PRIVATE_CLAUDE_THINKING",
		"REDACTED_BLOB",
		"ARG_SECRET_1",
		"ARG_SECRET_2",
		"/secret/auth.go",
		"OUTPUT_SECRET_1",
		"OUTPUT_SECRET_2",
		"SIDECHAIN_INTERNAL",
	)
}

func TestReadTranscriptCodexZstAndNoDuplicates(t *testing.T) {
	home := t.TempDir()
	folder := filepath.Join(t.TempDir(), "api")
	enc, _ := zstd.NewWriter(nil)
	log := strings.Join([]string{
		`{"type":"session_meta","payload":{"id":"x1","cwd":"` + jsonPath(folder) + `"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>CTX_HIDDEN</environment_context>"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"add rate limiting"}]}}`,
		`{"type":"event_msg","payload":{"type":"user_message","message":"add rate limiting"}}`,
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"add rate limiting"}]}}}`,
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"CODEX_REASONING_SECRET"}],"encrypted_content":"ENC_SECRET"}}`,
		`{"type":"event_msg","payload":{"type":"agent_reasoning","text":"CODEX_EVENT_REASONING"}}`,
		`{"type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{\"cmd\":\"echo CODEX_ARG_SECRET\"}","call_id":"call_1"}}`,
		`{"type":"response_item","payload":{"type":"function_call_output","call_id":"call_1","output":"CODEX_OUT_SECRET"}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","input":"*** PATCH_SECRET ***","call_id":"call_2"}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call_2","output":"PATCH_OUT_SECRET"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Added per-IP rate limiting."}]}}`,
		`{"type":"event_msg","payload":{"type":"agent_message","message":"Added per-IP rate limiting."}}`,
	}, "\n")
	f := filepath.Join(home, "sessions", "2026", "12", "03", "rollout-2026-12-03T10-00-00-x1.jsonl.zst")
	write(t, f, enc.EncodeAll([]byte(log), nil), time.Time{})
	write(t, filepath.Join(home, "session_index.jsonl"), []byte(`{"id":"x1","thread_name":"Rate limiting"}`), time.Time{})

	tr, err := ReadTranscript(ChatRef{Agent: "codex", Account: "cx", ID: "x1", Path: f, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	md := tr.Markdown()
	if strings.Count(md, "add rate limiting") != 1 {
		t.Fatalf("duplicate user turn in codex export:\n%s", md)
	}
	if strings.Count(md, "Added per-IP rate limiting.") != 1 {
		t.Fatalf("duplicate assistant turn in codex export:\n%s", md)
	}
	for _, want := range []string{
		"# Rate limiting\n",
		"- Tool: codex (cx)\n",
		"- Session: x1\n",
		"> Tools: `exec_command`, `apply_patch`\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
	assertNoLeak(t, md,
		"CTX_HIDDEN",
		"CODEX_REASONING_SECRET",
		"ENC_SECRET",
		"CODEX_EVENT_REASONING",
		"CODEX_ARG_SECRET",
		"CODEX_OUT_SECRET",
		"PATCH_SECRET",
		"PATCH_OUT_SECRET",
	)
}

func TestReadTranscriptCopilotDedupesTools(t *testing.T) {
	home := t.TempDir()
	folder := filepath.Join(t.TempDir(), "web")
	dir := filepath.Join(home, "session-state", "s1")
	f := filepath.Join(dir, "events.jsonl")
	ev := strings.Join([]string{
		`{"type":"session.start","data":{"context":{"cwd":"` + jsonPath(folder) + `"}}}`,
		`{"type":"user.message","data":{"content":"check the build"}}`,
		`{"type":"assistant.reasoning","data":{"content":"COPILOT_REASONING_EVENT"}}`,
		`{"type":"assistant.message","data":{"content":"Running checks.","reasoningText":"COPILOT_REASONING_FIELD","toolRequests":[{"toolCallId":"tc1","name":"bash","arguments":{"command":"COPILOT_ARG_1"}}]}}`,
		`{"type":"tool.execution_start","data":{"toolCallId":"tc1","toolName":"bash","arguments":{"command":"COPILOT_ARG_1"}}}`,
		`{"type":"tool.execution_complete","data":{"toolCallId":"tc1","result":{"content":"COPILOT_OUT_1"}}}`,
		`{"type":"tool.execution_start","data":{"toolCallId":"tc2","toolName":"view","arguments":{"path":"/secret/file"}}}`,
		`{"type":"tool.execution_complete","data":{"toolCallId":"tc2","result":{"content":"COPILOT_OUT_2"}}}`,
		`{"type":"assistant.message","data":{"content":"Build is green."}}`,
	}, "\n")
	write(t, f, []byte(ev), time.Time{})
	write(t, filepath.Join(dir, "workspace.yaml"), []byte("summary: 'Build check'\n"), time.Time{})

	tr, err := ReadTranscript(ChatRef{Agent: "copilot", Account: "cp", ID: "s1", Path: f, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	md := tr.Markdown()
	for _, want := range []string{
		"# Build check\n",
		"- Tool: copilot (cp)\n",
		"- Session: s1\n",
		"## User\n\ncheck the build\n",
		"## Assistant\n\nRunning checks.\n\n> Tools: `bash`, `view`\n\nBuild is green.\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
	assertNoLeak(t, md,
		"COPILOT_REASONING_EVENT",
		"COPILOT_REASONING_FIELD",
		"COPILOT_ARG_1",
		"COPILOT_OUT_1",
		"COPILOT_OUT_2",
		"/secret/file",
	)
}

func TestReadTranscriptGeminiReplayAndLegacyJSON(t *testing.T) {
	home := t.TempDir()
	folder := filepath.Join(t.TempDir(), "proj")
	sum := sha256.Sum256([]byte(folder))
	dir := filepath.Join(home, "tmp", hex.EncodeToString(sum[:]), "chats")
	f := filepath.Join(dir, "session-1.jsonl")
	write(t, f, []byte(strings.Join([]string{
		`{"sessionId":"g1","projectHash":"x"}`,
		`{"id":"m1","type":"user","content":[{"text":"tune cache"}]}`,
		`{"id":"m2","type":"gemini","thoughts":[{"subject":"plan","description":"GEMINI_THOUGHT_SECRET"}],"content":[{"text":"GEMINI_PART_THOUGHT","thought":true},{"text":"Checking config."}],"toolCalls":[{"id":"t1","name":"read_file","args":{"path":"GEMINI_ARG_SECRET"},"result":[{"text":"GEMINI_OUT_SECRET"}],"resultDisplay":"GEMINI_DISPLAY_SECRET"}]}`,
		`{"id":"m3","type":"user","content":"rewound prompt"}`,
		`{"$rewindTo":"m3"}`,
		`{"id":"m4","type":"gemini","content":"Cache tuned."}`,
		`{"$patch":{"id":"m4","content":"Cache tuned to 64MB."}}`,
		`{"$set":{"summary":"Cache tuning"}}`,
	}, "\n")), time.Time{})

	tr, err := ReadTranscript(ChatRef{Agent: "gemini", Account: "gm", ID: "g1", Path: f, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	md := tr.Markdown()
	for _, want := range []string{
		"# Cache tuning\n",
		"- Tool: gemini (gm)\n",
		"- Session: g1\n",
		"## User\n\ntune cache\n",
		"## Assistant\n\nChecking config.\n\n> Tool: `read_file`\n\nCache tuned to 64MB.\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
	assertNoLeak(t, md,
		"GEMINI_THOUGHT_SECRET",
		"GEMINI_PART_THOUGHT",
		"GEMINI_ARG_SECRET",
		"GEMINI_OUT_SECRET",
		"GEMINI_DISPLAY_SECRET",
		"rewound prompt",
	)

	// Legacy .json format with functionCall in content parts
	legacy := filepath.Join(dir, "session-0.json")
	write(t, legacy, []byte(`{"sessionId":"g0","projectHash":"x","summary":"Legacy","messages":[{"id":"a","type":"user","content":"hi"},{"id":"b","type":"gemini","content":[{"functionCall":{"name":"list_dir","args":{"path":"LEGACY_ARG"}}},{"text":"hello"}]}]}`), time.Time{})
	tr0, err := ReadTranscript(ChatRef{Agent: "gemini", Account: "gm", ID: "g0", Path: legacy, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	md0 := tr0.Markdown()
	if !strings.Contains(md0, "> Tool: `list_dir`\n\nhello\n") {
		t.Fatalf("legacy json:\n%s", md0)
	}
	assertNoLeak(t, md0, "LEGACY_ARG")
}

func TestReadTranscriptOpenCodeAndNoExtraExports(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".opencode-w", "opencode")
	folder := filepath.Join(t.TempDir(), "shop")
	var exported []string
	old := openCodeRun
	openCodeRun = func(dataHome, dir string, args ...string) ([]byte, error) {
		if len(args) >= 3 && args[0] == "session" && args[1] == "export" {
			exported = append(exported, args[2])
			if args[2] == "ses_fail" {
				return nil, errors.New("boom")
			}
			return []byte(`{"info":{"id":"ses_b","title":"Login page","directory":"` + jsonPath(folder) + `"},"messages":[
				{"id":"1","type":"user","text":"build login"},
				{"id":"2","type":"assistant","content":[
					{"type":"thinking","thinking":"OC_THINK_SECRET"},
					{"type":"reasoning","text":"OC_REASON_SECRET"},
					{"type":"text","text":"Working on it."},
					{"type":"tool_use","name":"bash","input":{"command":"OC_ARG_SECRET"}},
					{"type":"tool_result","content":"OC_OUT_SECRET"}
				]},
				{"info":{"role":"assistant"},"parts":[
					{"type":"tool","tool":"read","state":{"input":{"file":"OC_STATE_ARG"},"output":"OC_STATE_OUT"}},
					{"type":"text","text":"Done."}
				]},
				{"id":"3","type":"idle"}
			]}`), nil
		}
		b, _ := json.Marshal([]map[string]any{
			{"id": "ses_a", "title": "Other", "updated": 100, "directory": folder},
			{"id": "ses_b", "title": "Login page", "updated": 200, "directory": folder},
		})
		return b, nil
	}
	defer func() { openCodeRun = old }()

	found := FindOpenCodeByID(home, "ses_b", 50)
	if len(found) != 1 || found[0].ID != "ses_b" || len(exported) != 0 {
		t.Fatalf("FindOpenCodeByID should not export: found=%+v exported=%v", found, exported)
	}
	tr, err := ReadTranscript(ChatRef{Agent: "opencode", Account: "oc", ID: "ses_b", Title: found[0].Title, Folder: found[0].Folder, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(exported, ",") != "ses_b" {
		t.Fatalf("expected only ses_b exported, got %v", exported)
	}
	md := tr.Markdown()
	for _, want := range []string{
		"# Login page\n",
		"- Tool: opencode (oc)\n",
		"- Session: ses_b\n",
		"## User\n\nbuild login\n",
		"## Assistant\n\nWorking on it.\n\n> Tools: `bash`, `read`\n\nDone.\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
	assertNoLeak(t, md, "OC_THINK_SECRET", "OC_REASON_SECRET", "OC_ARG_SECRET", "OC_OUT_SECRET", "OC_STATE_ARG", "OC_STATE_OUT")

	if _, err := ReadTranscript(ChatRef{Agent: "opencode", Account: "oc", ID: "ses_fail", Home: home}); err == nil {
		t.Fatal("expected error when opencode session export fails")
	}
}

func TestMarkdownDeterminismAndToolFormatting(t *testing.T) {
	tr := Transcript{
		Agent:  "claude",
		ID:     "c1",
		Title:  "Line1\nLine2",
		Folder: "/proj/app",
		Turns: []Turn{
			{Role: "user", Blocks: []Block{{Text: "hello\r\nworld"}}},
			{Role: "assistant", Blocks: []Block{
				{Tools: []string{"read_file", "read_file", "tool`name", "bash\nline"}},
				{Text: "all set"},
			}},
		},
	}
	first := tr.Markdown()
	second := tr.Markdown()
	if first != second {
		t.Fatalf("non-deterministic markdown:\n%s\n---\n%s", first, second)
	}
	if strings.Contains(first, "\r") {
		t.Fatalf("CR leaked into markdown: %q", first)
	}
	if !strings.Contains(first, "# Line1 Line2\n") {
		t.Fatalf("multiline title not flattened:\n%s", first)
	}
	if !strings.Contains(first, "> Tools: `read_file` (x2), ``tool`name``, `bash line`\n") {
		t.Fatalf("tool line:\n%s", first)
	}
}

func TestDirectIDFindersAvoidReadingOtherConversations(t *testing.T) {
	// Claude: a broken/directory sibling file must not prevent finding c1
	p := tp(t)
	projDir := filepath.Join(p.ClaudeMain, "projects", "proj")
	c1 := filepath.Join(projDir, "c1.jsonl")
	write(t, c1, []byte(`{"type":"user","cwd":"/app","message":{"content":"hi"}}`), time.Time{})
	if err := os.MkdirAll(filepath.Join(projDir, "other.jsonl"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindClaudeByID(p, "c1"); len(got) != 1 || got[0].Path != c1 {
		t.Fatalf("FindClaudeByID: %+v", got)
	}
	// Path traversal rejected
	if got := FindClaudeByID(p, "../c1"); len(got) != 0 {
		t.Fatalf("path traversal matched: %+v", got)
	}

	// Codex: corrupt sibling .zst must not be opened when looking up x1
	cx := t.TempDir()
	enc, _ := zstd.NewWriter(nil)
	x1 := filepath.Join(cx, "sessions", "2026", "12", "03", "rollout-2026-12-03T10-00-00-x1.jsonl.zst")
	write(t, x1, enc.EncodeAll([]byte(`{"type":"session_meta","payload":{"id":"x1","cwd":"/api"}}`), nil), time.Time{})
	write(t, filepath.Join(cx, "sessions", "2026", "12", "03", "rollout-2026-12-03T11-00-00-bad.jsonl.zst"), []byte("not-zstd"), time.Time{})
	if got := FindCodexByID(cx, "x1"); len(got) != 1 || got[0].Path != x1 {
		t.Fatalf("FindCodexByID: %+v", got)
	}

	// Copilot: exact directory entry match
	cp := t.TempDir()
	s1 := filepath.Join(cp, "session-state", "s1", "events.jsonl")
	write(t, s1, []byte(`{"type":"session.start","data":{"context":{"cwd":"/web"}}}`), time.Time{})
	if got := FindCopilotByID(cp, "s1"); len(got) != 1 || got[0].Path != s1 {
		t.Fatalf("FindCopilotByID: %+v", got)
	}
	if got := FindCopilotByID(cp, "../s1"); len(got) != 0 {
		t.Fatalf("copilot path traversal matched: %+v", got)
	}

	// Gemini: header check matches g1 without failing on corrupt message lines in sibling g2
	gm := t.TempDir()
	g1 := filepath.Join(gm, "tmp", "p1", "chats", "session-1.jsonl")
	g2 := filepath.Join(gm, "tmp", "p1", "chats", "session-2.jsonl")
	write(t, g1, []byte(`{"sessionId":"g1","projectHash":"p1"}`+"\n"+`{"id":"1","type":"user","content":"ok"}`), time.Time{})
	write(t, g2, []byte(`{"sessionId":"g2","projectHash":"p1"}`+"\n"+strings.Repeat("x", 100000)), time.Time{})
	if got := FindGeminiByID(gm, "g1"); len(got) != 1 || got[0].Path != g1 {
		t.Fatalf("FindGeminiByID: %+v", got)
	}
}

func TestTranscriptMarkupAndInternalWrappers(t *testing.T) {
	const html = "<div>fix this</div>"
	parts := []any{map[string]any{"type": "text", "text": html}}
	for name, got := range map[string]string{
		"parts":         askParts(parts, "text"),
		"gemini string": geminiAskParts(html),
		"gemini parts":  geminiAskParts(parts),
	} {
		if got != html {
			t.Errorf("%s: got %q, want %q", name, got, html)
		}
	}
	if got, ok := codexUserEventText(map[string]any{"type": "user_message", "message": html}); !ok || got != html {
		t.Errorf("Codex user event: got %q, %v", got, ok)
	}
	var tb transcriptBuilder
	tb.addUser("<environment_context>ignored</environment_context>")
	tb.addUser("<system-reminder>ignored</system-reminder>\n" + html)
	tb.addUser("< 10 items")
	if len(tb.turns) != 2 || tb.turns[0].Blocks[0].Text != html || tb.turns[1].Blocks[0].Text != "< 10 items" {
		t.Fatalf("unexpected turns: %+v", tb.turns)
	}
}

func TestTranscriptRefusesChangedSession(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ agent, file, body string }{
		{"gemini", "session.json", `{"sessionId":"other","messages":[{"id":"a","type":"user","content":"other text"}]}`},
		{"codex", "rollout.jsonl", `{"type":"session_meta","payload":{"id":"other"}}`},
	} {
		path := filepath.Join(dir, tc.file)
		write(t, path, []byte(tc.body), time.Time{})
		tr, err := ReadTranscript(ChatRef{Agent: tc.agent, Path: path, ID: "original"})
		if err == nil || tr.ID != "" || len(tr.Turns) != 0 {
			t.Errorf("%s: unexpected transcript after ID changed: %+v, %v", tc.agent, tr, err)
		}
	}
}

func TestGeminiLinkedProjectAndSession(t *testing.T) {
	root := t.TempDir()
	home, project := filepath.Join(root, "home[1]"), filepath.Join(root, "project")
	chats := filepath.Join(project, "chats")
	for _, dir := range []string{filepath.Join(home, "tmp"), chats} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "original.json")
	write(t, path, []byte(`{"sessionId":"linked","messages":[{"id":"m","type":"user","content":"linked chat"}]}`), time.Time{})
	if err := os.Symlink(project, filepath.Join(home, "tmp", "project")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(path, filepath.Join(chats, "session-linked.json")); err != nil {
		t.Skip(err)
	}
	if chats := GeminiChats(home, 1); len(chats) != 1 || chats[0].ID != "linked" {
		t.Errorf("list: %+v", chats)
	}
	if hits := FindGeminiByID(home, "linked"); len(hits) != 1 || hits[0].ID != "linked" {
		t.Errorf("exact matches: %+v", hits)
	}
}

func TestMarkdownEscapesDisplayControls(t *testing.T) {
	tr := Transcript{Title: "heading\a", Turns: []Turn{{Role: "user", Blocks: []Block{{Text: "hello\x1b\u009b\n\t世界"}}}}}
	got := tr.Markdown()
	if strings.ContainsAny(got, "\a\x1b\u009b") || !strings.Contains(got, "\n\t世界") {
		t.Errorf("unsafe or missing output: %q", got)
	}
}

func TestFindCodexByIDNonStandardFilenameAndHeaderOnly(t *testing.T) {
	cx := t.TempDir()
	enc, _ := zstd.NewWriter(nil)

	// Non-standard .zst filename (ID omitted from filename) + large body that should not break lookup.
	nonStdZst := filepath.Join(cx, "sessions", "2026", "12", "01", "rollout-2026-12-01.jsonl.zst")
	write(t, nonStdZst, enc.EncodeAll([]byte(
		`{"type":"session_meta","payload":{"id":"dup1","cwd":"/api"}}`+"\n"+strings.Repeat("x", 100000),
	), nil), time.Time{})

	// Non-standard plain .jsonl filename with a different suffix.
	nonStdPlain := filepath.Join(cx, "sessions", "2026", "12", "02", "rollout-2026-12-02T10-00-00-renamed.jsonl")
	write(t, nonStdPlain, []byte(
		`{"type":"session_meta","payload":{"id":"plain1","cwd":"/web"}}`+"\n"+strings.Repeat("y", 100000),
	), time.Time{})

	// Corrupt .zst sorting before both valid files must be skipped cleanly without breaking decoder reuse.
	write(t, filepath.Join(cx, "sessions", "2026", "12", "09", "rollout-2026-12-09T11-00-00-corrupt.jsonl.zst"), []byte("not-zstd"), time.Time{})

	if got := FindCodexByID(cx, "dup1"); len(got) != 1 || got[0].Path != nonStdZst || got[0].Folder != "/api" {
		t.Fatalf("FindCodexByID non-standard zst: %+v", got)
	}
	if got := FindCodexByID(cx, "plain1"); len(got) != 1 || got[0].Path != nonStdPlain || got[0].Folder != "/web" {
		t.Fatalf("FindCodexByID non-standard plain: %+v", got)
	}
}

func TestFindByIDFollowsLinkedFolders(t *testing.T) {
	root := t.TempDir()
	p := tp(t)
	realProject := filepath.Join(root, "real-project")
	realSession := filepath.Join(root, "real-session")
	for _, d := range []string{realProject, realSession, filepath.Join(p.ClaudeMain, "projects"), filepath.Join(root, "copilot", "session-state")} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(realProject, "dup.jsonl"), []byte(`{"type":"user","message":{"role":"user","content":"hi"}}`+"\n"), time.Time{})
	write(t, filepath.Join(realSession, "events.jsonl"), []byte(`{"type":"user.message","data":{"content":"hi"}}`+"\n"), time.Time{})
	if err := os.Symlink(realProject, filepath.Join(p.ClaudeMain, "projects", "linked")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(realSession, filepath.Join(root, "copilot", "session-state", "dup")); err != nil {
		t.Skip(err)
	}
	if got := FindClaudeByID(p, "dup"); len(got) != 1 {
		t.Errorf("FindClaudeByID through a linked project folder: %+v", got)
	}
	if got := FindCopilotByID(filepath.Join(root, "copilot"), "dup"); len(got) != 1 {
		t.Errorf("FindCopilotByID through a linked session folder: %+v", got)
	}
}
