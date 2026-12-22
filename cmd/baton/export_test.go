package main

import (
	"bytes"
	"encoding/json"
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

func writeFixture(t *testing.T, path string, data []byte, mt time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if !mt.IsZero() {
		if err := os.Chtimes(path, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
}

func jsonEscapePath(s string) string { return strings.ReplaceAll(s, `\`, `\\`) }

// installFakeOpenCode puts a portable, zero-dependency fake `opencode` command on PATH that
// serves list.json / export-<id>.json from dataDir and logs every invocation to logFile.
func installFakeOpenCode(t *testing.T, dataDir, logFile string) {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("FAKE_OC_DIR", dataDir)
	t.Setenv("FAKE_OC_LOG", logFile)
	if runtime.GOOS == "windows" {
		cmd := "@echo off\r\n" +
			"echo %~1 %~2 %~3>>\"%FAKE_OC_LOG%\"\r\n" +
			"if \"%~2\"==\"list\" (type \"%FAKE_OC_DIR%\\list.json\" & exit /b 0)\r\n" +
			"if \"%~2\"==\"export\" (type \"%FAKE_OC_DIR%\\export-%~3.json\" & exit /b 0)\r\n" +
			"exit /b 1\r\n"
		writeFixture(t, filepath.Join(bin, "opencode.cmd"), []byte(cmd), time.Time{})
	} else {
		sh := "#!/bin/sh\n" +
			"printf '%s\\n' \"$*\" >> \"$FAKE_OC_LOG\"\n" +
			"case \"$2\" in\n" +
			"  list) cat \"$FAKE_OC_DIR/list.json\" ;;\n" +
			"  export) cat \"$FAKE_OC_DIR/export-$3.json\" ;;\n" +
			"  *) exit 1 ;;\n" +
			"esac\n"
		p := filepath.Join(bin, "opencode")
		writeFixture(t, p, []byte(sh), time.Time{})
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func exportSandbox(t *testing.T) (paths.Paths, string, string) {
	t.Helper()
	uh := sandbox(t)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")

	p := paths.FromEnv()
	cx := filepath.Join(uh, ".codex")
	cp := filepath.Join(uh, ".copilot")
	gm := filepath.Join(uh, ".gemini")
	oc := filepath.Join(uh, ".opencode-oc", "opencode")

	if err := accounts.Save(p, []accounts.Account{
		{Name: "main", Agent: "claude"},
		{Name: "cx", Dir: cx, Agent: "codex"},
		{Name: "cp", Dir: cp, Agent: "copilot"},
		{Name: "gm", Dir: gm, Agent: "gemini"},
		{Name: "oc", Dir: oc, Agent: "opencode"},
	}); err != nil {
		t.Fatal(err)
	}

	proj := filepath.Join(uh, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	// Claude chat (c1)
	claudeLog := strings.Join([]string{
		`{"type":"user","cwd":"` + jsonEscapePath(proj) + `","message":{"content":"fix login redirect"}}`,
		`{"type":"user","message":{"content":"<system-reminder>SECRET_CLAUDE_CONTEXT</system-reminder>"}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"SECRET_CLAUDE_THINK"},{"type":"text","text":"Checking routes."},{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"SECRET_CLAUDE_ARG"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"SECRET_CLAUDE_OUT"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Fixed redirect."}]}}`,
		`{"type":"user","message":{"content":"fix this"}}`,
		`{"type":"user","message":{"content":"<div>fix this</div>"}}`,
		`{"type":"ai-title","aiTitle":"Claude Login Fix"}`,
	}, "\n")
	writeFixture(t, filepath.Join(claude.ProjectDir(p, proj), "c1.jsonl"), []byte(claudeLog), now)

	// Second Claude chat (c2) to test ambiguity on "login"
	writeFixture(t, filepath.Join(claude.ProjectDir(p, proj), "c2.jsonl"),
		[]byte(`{"type":"user","cwd":"`+jsonEscapePath(proj)+`","message":{"content":"audit login cookies"}}`+"\n"+`{"type":"ai-title","aiTitle":"Login Audit"}`),
		now.Add(-time.Minute))

	// Codex chat (x1, zst compressed)
	enc, _ := zstd.NewWriter(nil)
	codexLog := strings.Join([]string{
		`{"type":"session_meta","payload":{"id":"x1","cwd":"` + jsonEscapePath(proj) + `"}}`,
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"codex unique prompt"}]}}}`,
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"SECRET_CODEX_THINK"}]}}`,
		`{"type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{\"cmd\":\"SECRET_CODEX_ARG\"}","call_id":"call1"}}`,
		`{"type":"response_item","payload":{"type":"function_call_output","call_id":"call1","output":"SECRET_CODEX_OUT"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Codex reply."}]}}`,
	}, "\n")
	writeFixture(t, filepath.Join(cx, "sessions", "2026", "12", "10", "rollout-2026-12-10T12-00-00-x1.jsonl.zst"), enc.EncodeAll([]byte(codexLog), nil), now.Add(-2*time.Minute))
	writeFixture(t, filepath.Join(cx, "session_index.jsonl"), []byte(`{"id":"x1","thread_name":"Codex Task"}`), now)

	// Copilot chat (s1)
	copilotLog := strings.Join([]string{
		`{"type":"session.start","data":{"context":{"cwd":"` + jsonEscapePath(proj) + `"}}}`,
		`{"type":"user.message","data":{"content":"copilot unique prompt"}}`,
		`{"type":"assistant.message","data":{"content":"Running build.","reasoningText":"SECRET_CP_THINK","toolRequests":[{"toolCallId":"c1","name":"bash","arguments":{"cmd":"SECRET_CP_ARG"}}]}}`,
		`{"type":"tool.execution_start","data":{"toolCallId":"c1","toolName":"bash","arguments":{"cmd":"SECRET_CP_ARG"}}}`,
		`{"type":"tool.execution_complete","data":{"toolCallId":"c1","result":{"content":"SECRET_CP_OUT"}}}`,
		`{"type":"assistant.message","data":{"content":"Copilot reply."}}`,
	}, "\n")
	writeFixture(t, filepath.Join(cp, "session-state", "s1", "events.jsonl"), []byte(copilotLog), now.Add(-3*time.Minute))
	writeFixture(t, filepath.Join(cp, "session-state", "s1", "workspace.yaml"), []byte("summary: 'Copilot Task'\n"), now)

	// Gemini chat (g1)
	key, _ := filepath.Abs(proj)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	reg, _ := json.Marshal(map[string]any{"projects": map[string]string{key: "proj-slug"}})
	writeFixture(t, filepath.Join(gm, "projects.json"), reg, now)
	geminiLog := strings.Join([]string{
		`{"sessionId":"g1","projectHash":"proj-slug"}`,
		`{"id":"m1","type":"user","content":[{"text":"gemini unique prompt"}]}`,
		`{"id":"m2","type":"gemini","thoughts":[{"description":"SECRET_GM_THINK"}],"content":[{"text":"Gemini reply."}],"toolCalls":[{"id":"t1","name":"read_file","args":{"path":"SECRET_GM_ARG"},"result":[{"text":"SECRET_GM_OUT"}]}]}`,
		`{"$set":{"summary":"Gemini Task"}}`,
	}, "\n")
	writeFixture(t, filepath.Join(gm, "tmp", "proj-slug", "chats", "session-1.jsonl"), []byte(geminiLog), now.Add(-4*time.Minute))

	// OpenCode fake data (ses_b + sibling ses_a which must never be exported)
	ocData := filepath.Join(uh, "oc-data")
	ocLog := filepath.Join(uh, "oc-calls.log")
	listJSON, _ := json.Marshal([]map[string]any{
		{"id": "ses_b", "title": "OpenCode Task", "updated": now.Add(-5 * time.Minute).UnixMilli(), "directory": proj},
		{"id": "ses_a", "title": "Other OpenCode", "updated": now.Add(-6 * time.Minute).UnixMilli(), "directory": proj},
	})
	writeFixture(t, filepath.Join(ocData, "list.json"), listJSON, now)
	exportB := `{"info":{"id":"ses_b","title":"OpenCode Task","directory":"` + jsonEscapePath(proj) + `"},"messages":[{"id":"1","type":"user","text":"opencode unique prompt"},{"id":"2","type":"assistant","content":[{"type":"thinking","thinking":"SECRET_OC_THINK"},{"type":"tool_use","name":"grep","input":{"pattern":"SECRET_OC_ARG"}},{"type":"tool_result","content":"SECRET_OC_OUT"},{"type":"text","text":"OpenCode reply."}]}]}`
	writeFixture(t, filepath.Join(ocData, "export-ses_b.json"), []byte(exportB), now)
	installFakeOpenCode(t, ocData, ocLog)

	return p, proj, ocLog
}

func TestExportAllBackends(t *testing.T) {
	_, _, ocLog := exportSandbox(t)

	cases := []struct {
		name      string
		args      []string
		want      []string
		forbidden []string
	}{
		{
			name:      "claude by id",
			args:      []string{"export", "c1", "--md"},
			want:      []string{"# Claude Login Fix", "- Tool: claude", "- Session: c1", "fix login redirect", "> Tool: `Read`", "Fixed redirect.", "\n## User\n\nfix this\n", "\n## User\n\n<div>fix this</div>\n"},
			forbidden: []string{"SECRET_CLAUDE_CONTEXT", "<system-reminder>", "SECRET_CLAUDE_THINK", "SECRET_CLAUDE_ARG", "SECRET_CLAUDE_OUT"},
		},
		{
			name:      "codex by search text",
			args:      []string{"export", "--md", "codex", "unique"},
			want:      []string{"# Codex Task", "- Tool: codex (cx)", "- Session: x1", "codex unique prompt", "> Tool: `exec_command`", "Codex reply."},
			forbidden: []string{"SECRET_CODEX_THINK", "SECRET_CODEX_ARG", "SECRET_CODEX_OUT"},
		},
		{
			name:      "copilot by id",
			args:      []string{"export", "s1"},
			want:      []string{"# Copilot Task", "- Tool: copilot (cp)", "- Session: s1", "copilot unique prompt", "> Tool: `bash`", "Copilot reply."},
			forbidden: []string{"SECRET_CP_THINK", "SECRET_CP_ARG", "SECRET_CP_OUT"},
		},
		{
			name:      "gemini by search text",
			args:      []string{"export", "gemini unique prompt"},
			want:      []string{"# Gemini Task", "- Tool: gemini (gm)", "- Session: g1", "gemini unique prompt", "> Tool: `read_file`", "Gemini reply."},
			forbidden: []string{"SECRET_GM_THINK", "SECRET_GM_ARG", "SECRET_GM_OUT"},
		},
		{
			name:      "opencode by id",
			args:      []string{"export", "ses_b"},
			want:      []string{"# OpenCode Task", "- Tool: opencode (oc)", "- Session: ses_b", "opencode unique prompt", "> Tool: `grep`", "OpenCode reply."},
			forbidden: []string{"SECRET_OC_THINK", "SECRET_OC_ARG", "SECRET_OC_OUT"},
		},
		{
			name:      "opencode by search text",
			args:      []string{"export", "OpenCode Task"},
			want:      []string{"# OpenCode Task", "- Tool: opencode (oc)", "- Session: ses_b", "opencode unique prompt", "> Tool: `grep`", "OpenCode reply."},
			forbidden: []string{"SECRET_OC_THINK", "SECRET_OC_ARG", "SECRET_OC_OUT"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(tc.args, &out, &errOut); code != 0 {
				t.Fatalf("code %d err=%q out=%q", code, errOut.String(), out.String())
			}
			md := out.String()
			for _, w := range tc.want {
				if !strings.Contains(md, w) {
					t.Errorf("missing %q in:\n%s", w, md)
				}
			}
			for _, f := range tc.forbidden {
				if strings.Contains(md, f) {
					t.Errorf("leaked %q in:\n%s", f, md)
				}
			}
		})
	}

	// OpenCode must never export sibling conversation ses_a during any of the above lookups.
	logBytes, err := os.ReadFile(ocLog)
	if err != nil {
		t.Fatalf("read fake opencode log: %v", err)
	}
	logText := string(logBytes)
	if strings.Contains(logText, "export ses_a") {
		t.Fatalf("opencode exported unrelated session ses_a:\n%s", logText)
	}
	if strings.Count(logText, "export ses_b") != 2 {
		t.Fatalf("expected exactly 2 opencode exports of ses_b (id + search), log:\n%s", logText)
	}
}

func TestExportSeparateClaudeAccountAndBrokenAccounts(t *testing.T) {
	uh := sandbox(t)
	p := paths.FromEnv()
	workDir := filepath.Join(uh, ".claude-work")
	if err := accounts.Save(p, []accounts.Account{
		{Name: "main", Agent: "claude"},
		{Name: "work", Dir: workDir, Agent: "claude", Separate: true},
	}); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(uh, "work-proj")
	workPaths := paths.Paths{BatonHome: p.BatonHome, UserHome: uh, ClaudeMain: workDir}
	writeFixture(t, filepath.Join(claude.ProjectDir(workPaths, proj), "w1.jsonl"),
		[]byte(`{"type":"user","cwd":"`+jsonEscapePath(proj)+`","message":{"content":"ship work feature"}}`+"\n"+
			`{"type":"assistant","message":{"content":[{"type":"text","text":"Shipped."}]}}`+"\n"+
			`{"type":"ai-title","aiTitle":"Work Feature"}`),
		time.Now())

	var out, errOut bytes.Buffer
	if code := run([]string{"export", "w1"}, &out, &errOut); code != 0 {
		t.Fatalf("separate claude export: code %d err=%q", code, errOut.String())
	}
	for _, want := range []string{"# Work Feature\n", "- Tool: claude (work)\n", "- Session: w1\n", "ship work feature", "Shipped."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}

	// Unreadable accounts.json must fail instead of silently hiding non-main accounts
	acc := filepath.Join(uh, ".baton", "accounts.json")
	if err := os.Remove(acc); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(acc, 0o755); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"export", "w1"}, &out, &errOut); code != 1 || errOut.Len() == 0 {
		t.Fatalf("unreadable accounts.json must fail: code %d err=%q", code, errOut.String())
	}
}

func TestExportOutputFileAndOverwriteSafety(t *testing.T) {
	exportSandbox(t)
	dir := t.TempDir()

	// Baseline stdout output
	var stdoutBuf, errBuf bytes.Buffer
	if code := run([]string{"export", "c1"}, &stdoutBuf, &errBuf); code != 0 {
		t.Fatalf("stdout export: code %d err=%q", code, errBuf.String())
	}

	// Deterministic second run
	var stdoutBuf2 bytes.Buffer
	if code := run([]string{"export", "c1"}, &stdoutBuf2, &errBuf); code != 0 || stdoutBuf.String() != stdoutBuf2.String() {
		t.Fatalf("non-deterministic output")
	}

	// Write to new file with -o
	outFile := filepath.Join(dir, "chat.md")
	var out, errOut bytes.Buffer
	if code := run([]string{"export", "c1", "--md", "-o", outFile}, &out, &errOut); code != 0 {
		t.Fatalf("-o write failed: code %d err=%q", code, errOut.String())
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(outFile)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("chat export is accessible to other users: %v", info.Mode())
		}
	}
	got, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != stdoutBuf.String() {
		t.Fatalf("file content differs from stdout:\nfile=%q\nstdout=%q", string(got), stdoutBuf.String())
	}

	// Refuse to overwrite an existing file (using -o=file syntax as well)
	if err := os.WriteFile(outFile, []byte("keep-original"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"export", "-o=" + outFile, "c1"}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "already exists") {
		t.Fatalf("overwrite must fail: code %d out=%q err=%q", code, out.String(), errOut.String())
	}
	if b, _ := os.ReadFile(outFile); string(b) != "keep-original" {
		t.Fatalf("existing file was modified: %q", string(b))
	}

	// Refuse existing directory
	out.Reset()
	errOut.Reset()
	if code := run([]string{"export", "c1", "-o", dir}, &out, &errOut); code != 1 {
		t.Fatalf("directory output must fail: code %d", code)
	}

	// Refuse symlink (dangling or valid) so we never clobber through a link
	if runtime.GOOS != "windows" {
		target := filepath.Join(dir, "never-created.md")
		link := filepath.Join(dir, "dangling.md")
		if err := os.Symlink(target, link); err == nil {
			out.Reset()
			errOut.Reset()
			if code := run([]string{"export", "c1", "-o", link}, &out, &errOut); code != 1 {
				t.Fatalf("dangling symlink must fail: code %d err=%q", code, errOut.String())
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatal("wrote through dangling symlink")
			}
		}
	}

	// Missing or ambiguous matches must NOT create -o file
	missingOut := filepath.Join(dir, "should-not-exist.md")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"export", "no-such-chat", "-o", missingOut}, &out, &errOut); code != 1 {
		t.Fatalf("missing match: code %d", code)
	}
	if _, err := os.Lstat(missingOut); !os.IsNotExist(err) {
		t.Fatal("missing match created output file")
	}
	if code := run([]string{"export", "login", "-o", missingOut}, &out, &errOut); code != 1 {
		t.Fatalf("ambiguous match: code %d", code)
	}
	if _, err := os.Lstat(missingOut); !os.IsNotExist(err) {
		t.Fatal("ambiguous match created output file")
	}
}

func TestExportFlagsErrorsAndAmbiguity(t *testing.T) {
	uh := sandbox(t)
	d := filepath.Join(uh, ".claude", "projects", "C--app")
	writeFixture(t, filepath.Join(d, "c1.jsonl"), []byte(`{"type":"user","cwd":"C:/app","message":{"content":"flag --md literal"}}`+"\n"+`{"type":"ai-title","aiTitle":"Literal flag"}`), time.Now())
	writeFixture(t, filepath.Join(d, "c2.jsonl"), []byte(`{"type":"user","cwd":"C:/app","message":{"content":"shared word alpha"}}`+"\n"+`{"type":"ai-title","aiTitle":"Alpha One"}`), time.Now())
	writeFixture(t, filepath.Join(d, "c3.jsonl"), []byte(`{"type":"user","cwd":"C:/app","message":{"content":"shared word alpha"}}`+"\n"+`{"type":"ai-title","aiTitle":"Alpha Two"}`), time.Now().Add(-time.Minute))

	// Invalid usages -> exit code 2
	for _, bad := range [][]string{
		{"export"},
		{"export", "--md"},
		{"export", "-o", filepath.Join(t.TempDir(), "x.md")},
		{"export", "c1", "-o"},
		{"export", "c1", "-o="},
		{"export", "c1", "-o", "a.md", "-o", "b.md"},
		{"export", "c1", "--unknown"},
		{"export", "--"},
	} {
		var out, errOut bytes.Buffer
		if code := run(bad, &out, &errOut); code != 2 || errOut.Len() == 0 {
			t.Errorf("%v: want code 2 with usage, got %d out=%q err=%q", bad, code, out.String(), errOut.String())
		}
	}

	// Literal flag query after --
	var out, errOut bytes.Buffer
	if code := run([]string{"export", "--", "--md"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "Literal flag") {
		t.Fatalf("-- --md: code %d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Ambiguous query prints IDs on stderr and nothing on stdout
	out.Reset()
	errOut.Reset()
	if code := run([]string{"export", "alpha"}, &out, &errOut); code != 1 || out.Len() != 0 ||
		!strings.Contains(errOut.String(), "multiple chats match") ||
		!strings.Contains(errOut.String(), "c2") || !strings.Contains(errOut.String(), "c3") {
		t.Fatalf("ambiguous: code %d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Stdout write error fails command
	errOut.Reset()
	if code := run([]string{"export", "c1"}, failWriter{}, &errOut); code != 1 {
		t.Fatalf("stdout write failure must return 1, got %d", code)
	}
}

func TestExportMissingOutputPath(t *testing.T) {
	if _, _, ok := parseExportArgs([]string{"id", "-o", "--md"}); ok {
		t.Fatal("expected a missing output path")
	}
}
