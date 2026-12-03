package launch

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/paths"
)

func tp(t *testing.T) paths.Paths {
	uh := t.TempDir()
	return paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
}

func TestChildEnv(t *testing.T) {
	base := []string{"PATH=/bin", "claude_config_dir=old", "KEEP=1"}
	got := strings.Join(childEnv(base, map[string]string{"CLAUDE_CONFIG_DIR": "", "BATON_RUN_ID": "r1"}), ";")
	if runtime.GOOS == "windows" {
		if strings.Contains(strings.ToLower(got), "claude_config_dir") || !strings.Contains(got, "BATON_RUN_ID=r1") {
			t.Fatalf("got %s", got)
		}
	} else if !strings.Contains(got, "BATON_RUN_ID=r1") || !strings.Contains(got, "KEEP=1") {
		t.Fatalf("got %s", got)
	}
	got = strings.Join(childEnv([]string{"CLAUDE_CONFIG_DIR=old"}, map[string]string{"CLAUDE_CONFIG_DIR": "new"}), ";")
	if got != "CLAUDE_CONFIG_DIR=new" {
		t.Fatalf("got %s", got)
	}
}

func TestUsedChat(t *testing.T) {
	p := tp(t)
	cwd := filepath.Join(p.UserHome, "proj")
	r := Real{P: p, Out: &bytes.Buffer{}, Cwd: cwd}
	os.MkdirAll(filepath.Join(p.BatonHome, "runs"), 0o755)
	os.WriteFile(filepath.Join(p.BatonHome, "runs", "r1.txt"), []byte("reported\n"), 0o644)
	if id, g := r.UsedChat("r1", 0, "chosen"); id != "reported" || g {
		t.Fatalf("got %s %v", id, g)
	}
	if _, err := os.Stat(filepath.Join(p.BatonHome, "runs", "r1.txt")); err == nil {
		t.Fatal("runs file not removed")
	}
	if id, g := r.UsedChat("r2", 0, "chosen"); id != "chosen" || g {
		t.Fatalf("fallback: %s %v", id, g)
	}
	d := claude.ProjectDir(p, cwd)
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "changed.jsonl"), []byte(`{"type":"user"}`), 0o644)
	if id, g := r.UsedChat("r3", time.Now().UnixMilli(), ""); id != "changed" || !g {
		t.Fatalf("guess: %s %v", id, g)
	}
}

// realPath resolves symlinks (macOS temp folders live under /var -> /private/var).
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// A stand-in claude records its arguments and environment.
func fakeClaude(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	bin := t.TempDir()
	js := filepath.Join(bin, "rec.js")
	os.WriteFile(js, []byte(`require('fs').writeFileSync(process.env.REC_FILE, JSON.stringify({args: process.argv.slice(2), cfg: process.env.CLAUDE_CONFIG_DIR || '', run: process.env.BATON_RUN_ID || '', cwd: process.cwd()}))`), 0o644)
	if runtime.GOOS == "windows" {
		os.WriteFile(filepath.Join(bin, "claude.cmd"), []byte("@ECHO off\r\nSET dp0=%~dp0\r\n\"%_prog%\"  \"%dp0%\\rec.js\" %*\r\n"), 0o644)
	} else {
		os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nexec \""+node+"\" \""+js+"\" \"$@\"\n"), 0o755)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return bin
}

func TestRealClaudeStartsAsAccount(t *testing.T) {
	fakeClaude(t)
	p := tp(t)
	rec := filepath.Join(t.TempDir(), "rec.json")
	t.Setenv("REC_FILE", rec)
	work := accounts.Account{Name: "work", Dir: filepath.Join(p.UserHome, ".claude-work"), Model: "opus", Agent: "claude"}
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, work})
	cwd := t.TempDir()
	var out bytes.Buffer
	Real{P: p, Out: &out, Cwd: cwd}.Claude(work, []string{"fix the 100% \"bug\"", "--session-id", "S"}, "run7")
	var got struct {
		Args          []string
		Cfg, Run, Cwd string
	}
	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatalf("claude did not run: %v\n%s", err, out.String())
	}
	json.Unmarshal(b, &got)
	if strings.Join(got.Args, "|") != `--model|opus|fix the 100% "bug"|--session-id|S` || got.Cfg != work.Dir || got.Run != "run7" || !accounts.Under(realPath(got.Cwd), realPath(cwd)) {
		t.Fatalf("got %+v", got)
	}
	if accounts.ReadLast(p) != "work" || !strings.Contains(out.String(), "Starting Claude as 'work'") || !strings.Contains(out.String(), "is not logged in yet") {
		t.Fatalf("last %q out %q", accounts.ReadLast(p), out.String())
	}
	if _, err := os.Lstat(filepath.Join(work.Dir, "projects")); err != nil {
		t.Fatal("shared folders not linked before launch")
	}
	// main account: CLAUDE_CONFIG_DIR removed even if set in the parent
	t.Setenv("CLAUDE_CONFIG_DIR", "somewhere")
	Real{P: p, Out: &out, Cwd: cwd}.Claude(accounts.Account{Name: "main", Agent: "claude"}, nil, "")
	b, _ = os.ReadFile(rec)
	json.Unmarshal(b, &got)
	if got.Cfg != "" {
		t.Fatalf("CLAUDE_CONFIG_DIR leaked to the main account: %q", got.Cfg)
	}
}

func TestMCPNotesShowErrors(t *testing.T) {
	got := strings.Join(mcpNotes([]string{"work"}, []error{errors.New("MCP sync: could not update cx: locked")}), "|")
	if !strings.Contains(got, "MCP servers shared to: work") || !strings.Contains(got, "could not update cx: locked") {
		t.Fatalf("got %q", got)
	}
}
