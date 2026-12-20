package claude

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/paths"
)

func tp(t *testing.T) paths.Paths {
	uh := t.TempDir()
	return paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
}

func put(t *testing.T, f, s string, mt time.Time) {
	t.Helper()
	os.MkdirAll(filepath.Dir(f), 0o755)
	os.WriteFile(f, []byte(s), 0o644)
	if !mt.IsZero() {
		os.Chtimes(f, mt, mt)
	}
}

func TestRecentChatsTitlesAndOrder(t *testing.T) {
	p := tp(t)
	folder := `C:\code\my app`
	dir := filepath.Join(p.ClaudeMain, "projects", "C--code-my-app")
	now := time.Now()
	put(t, filepath.Join(dir, "old.jsonl"), `{"type":"user"}`+"\n"+`{"type":"ai-title","aiTitle":"Old  chat"}`, now.Add(-2*time.Hour))
	put(t, filepath.Join(dir, "new.jsonl"), `{"type":"user"}`+"\n"+`{"type":"ai-title","aiTitle":"AI"}`+"\n"+`{"type":"custom-title","customTitle":"Mine"}`, now.Add(-time.Minute))
	put(t, filepath.Join(dir, "empty.jsonl"), `{"type":"summary"}`, now)
	put(t, filepath.Join(dir, "notitle.jsonl"), `{"type":"user"}`, now.Add(-3*time.Hour))
	got := RecentChats(p, folder, 6, 0)
	if len(got) != 3 || got[0].ID != "new" || got[0].Title != "Mine" || got[1].Title != "Old chat" || got[2].Title != "(untitled)" {
		t.Fatalf("got %+v", got)
	}
	if len(RecentChats(p, folder, 1, 0)) != 1 {
		t.Fatal("limit ignored")
	}
	if n := len(RecentChats(p, folder, 6, now.Add(-90*time.Minute).UnixMilli())); n != 1 {
		t.Fatalf("since filter: %d", n)
	}
	if tsv := ChatsTSV(got[:1]); !strings.HasPrefix(tsv, "new\t") || strings.Count(tsv, "\t") != 2 || strings.HasSuffix(tsv, "\n") {
		t.Fatalf("tsv %q", tsv)
	}
}

func TestUsageTableGolden(t *testing.T) {
	p := tp(t)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	accounts.Save(p, []accounts.Account{
		{Name: "main", Agent: "claude"},
		{Name: "work", Dir: filepath.Join(p.UserHome, ".claude-work"), Agent: "claude"},
		{Name: "new", Dir: filepath.Join(p.UserHome, ".claude-new"), Agent: "claude"},
		{Name: "cx", Dir: filepath.Join(p.UserHome, ".codex"), Agent: "codex"},
	})
	ms := now.UnixMilli()
	sec := now.Unix()
	put(t, filepath.Join(p.BatonHome, "usage", "main.json"),
		`{"five_hour":{"used_percentage":42.5,"resets_at":`+itoa(sec+3*3600+600)+`},"seven_day":{"used_percentage":10,"resets_at":`+itoa(sec+3*86400+7200)+`},"updatedAt":`+itoa(ms-5*60000)+`}`, time.Time{})
	put(t, filepath.Join(p.BatonHome, "usage", "work.json"),
		`{"five_hour":{"used_percentage":99,"resets_at":`+itoa(sec-60)+`},"seven_day":{"used_percentage":null},"updatedAt":`+itoa(ms-3*86400000)+`}`, time.Time{})
	got := UsageTable(p, filepath.Join(p.UserHome, ".claude-work"), now)
	want := strings.Join([]string{
		"Account  5h used                               5h resets in  5h pace  7d used  7d resets in  7d pace  Data from",
		"-------  ------------------------------------  ------------  -------  -------  ------------  -------  ---------",
		"  main   43%                                   3h 10m        -        10%      3d 2h         -        5m ago",
		"* work   0% (reset)                            -             -        -        -             -        3d ago",
		"  new    no data yet - open this account once",
		"",
		"* = account of this session. Numbers update while an account is in use.",
		""}, "\n")
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestUsageTableIncludesPace(t *testing.T) {
	p := tp(t)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}})
	put(t, filepath.Join(p.BatonHome, "usage", "main.json"), `{"five_hour":{"used_percentage":80,"resets_at":`+itoa(now.Add(time.Hour).Unix())+`},"updatedAt":`+itoa(now.UnixMilli())+`}`, time.Time{})
	history := `{"t":` + itoa(now.Add(-20*time.Minute).UnixMilli()) + `,"f":70,"s":-1}
{"t":` + itoa(now.Add(-10*time.Minute).UnixMilli()) + `,"f":75,"s":-1}
`
	put(t, filepath.Join(p.BatonHome, "usage", "main.history.jsonl"), history, time.Time{})
	got := UsageTable(p, p.ClaudeMain, now)
	if !strings.Contains(got, "5h pace") || !strings.Contains(got, "at 30.0%/h, limit in 40m") {
		t.Fatalf("usage table = %s", got)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func mcpSetup(t *testing.T) (paths.Paths, string, string) {
	p := tp(t)
	work := filepath.Join(p.UserHome, ".claude-work")
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "work", Dir: work, Agent: "claude"}, {Name: "cx", Dir: filepath.Join(p.UserHome, ".codex"), Agent: "codex"}})
	return p, filepath.Join(p.UserHome, ".claude.json"), filepath.Join(work, ".claude.json")
}

func TestMCPUnionKeepsOtherKeysAndOrder(t *testing.T) {
	p, mainF, workF := mcpSetup(t)
	put(t, mainF, `{"zeta": 1, "mcpServers": {"git": {"command": "git-mcp"}}, "alpha": {"b": 2, "a": 1}}`, time.Now().Add(-time.Hour))
	put(t, workF, `{"numStartups": 5, "mcpServers": {"web": {"url": "https://x"}}}`, time.Now())
	updated, errs := SyncMCP(p)
	if len(errs) != 0 || len(updated) != 2 {
		t.Fatalf("updated %v errs %v", updated, errs)
	}
	m, _ := os.ReadFile(mainF)
	want := "{\n  \"zeta\": 1,\n  \"mcpServers\": {\n    \"git\": {\n      \"command\": \"git-mcp\"\n    },\n    \"web\": {\n      \"url\": \"https://x\"\n    }\n  },\n  \"alpha\": {\n    \"b\": 2,\n    \"a\": 1\n  }\n}"
	if string(m) != want {
		t.Fatalf("main file:\n%s", m)
	}
	if w, _ := os.ReadFile(workF); !strings.Contains(string(w), `"git"`) || !strings.Contains(string(w), `"numStartups": 5`) {
		t.Fatalf("work file:\n%s", w)
	}
	if lines := ListMCP(p); len(lines) != 2 || lines[0] != "git  (main, work)" {
		t.Fatalf("list %v", lines)
	}
	// second sync changes nothing
	if updated, _ := SyncMCP(p); len(updated) != 0 {
		t.Fatalf("second sync updated %v", updated)
	}
}

func TestMCPChangedCopyWins(t *testing.T) {
	p, mainF, workF := mcpSetup(t)
	put(t, mainF, `{"mcpServers": {"git": {"command": "v1"}}}`, time.Now().Add(-time.Hour))
	put(t, workF, `{"mcpServers": {"git": {"command": "v1"}}}`, time.Now().Add(-time.Hour))
	SyncMCP(p)
	put(t, mainF, `{"mcpServers": {"git": {"command": "v2"}}}`, time.Now().Add(-30*time.Minute)) // changed, but older file
	os.Chtimes(workF, time.Now(), time.Now())                                                    // unchanged, newer file
	SyncMCP(p)
	if w, _ := os.ReadFile(workF); !strings.Contains(string(w), `"v2"`) {
		t.Fatalf("changed copy lost: %s", w)
	}
}

func TestMCPRemove(t *testing.T) {
	p, mainF, workF := mcpSetup(t)
	put(t, mainF, `{"mcpServers": {"git": {}, "web": {}}}`, time.Time{})
	put(t, workF, `{"mcpServers": {"git": {}}}`, time.Time{})
	if _, err := RemoveMCP(p, ""); err == nil {
		t.Fatal("empty name accepted")
	}
	failed, err := RemoveMCP(p, "git")
	if err != nil || len(failed) != 0 {
		t.Fatalf("%v %v", failed, err)
	}
	for _, f := range []string{mainF, workF} {
		if b, _ := os.ReadFile(f); strings.Contains(string(b), "git") {
			t.Fatalf("%s still has git: %s", f, b)
		}
	}
}

func TestMCPUnreadableFileNeverWritten(t *testing.T) {
	p, mainF, workF := mcpSetup(t)
	put(t, mainF, `{"mcpServers": {"git": {}}}`, time.Time{})
	put(t, workF, `{broken`, time.Time{})
	SyncMCP(p)
	if b, _ := os.ReadFile(workF); string(b) != `{broken` {
		t.Fatal("unreadable file was overwritten")
	}
}

func TestSnapshotFractionalResetsAt(t *testing.T) {
	p := tp(t)
	put(t, SnapshotFile(p, "main"), `{"updatedAt":1,"five_hour":{"used_percentage":12.5,"resets_at":1733241600.5}}`, time.Time{})
	s, ok := ReadSnapshot(p, "main")
	if !ok || s.FiveHour == nil || s.FiveHour.ResetsAt != 1733241600.5 {
		t.Fatalf("snapshot with a fractional resets_at not read: %+v %v", s, ok)
	}
}

func TestMCPSkipsSeparateAccounts(t *testing.T) {
	p, mainF, workF := mcpSetup(t)
	accounts.SetSeparate(p, "work", true)
	put(t, mainF, `{"mcpServers": {"git": {"command": "git-mcp"}}}`, time.Now().Add(-time.Hour))
	put(t, workF, `{"mcpServers": {"web": {"url": "https://x"}}}`, time.Now())
	if updated, errs := SyncMCP(p); len(updated)+len(errs) != 0 {
		t.Fatalf("a separate account must not share MCP servers: %v %v", updated, errs)
	}
	if m, _ := os.ReadFile(mainF); strings.Contains(string(m), "web") {
		t.Fatal("work's server leaked into main")
	}
}
