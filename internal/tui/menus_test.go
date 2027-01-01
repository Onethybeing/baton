package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/paths"
)

// fakeTerm answers menus and prompts from a script and records what was shown.
type fakeTerm struct {
	answers []string // per Menu: "2" (1-based item), "esc", or a letter ("M"); per Prompt: the text; per Key: the key
	menus   [][]string
	titles  []string
	sels    []int // preselected row per Menu
	printed []string
}

func (f *fakeTerm) next() string {
	if len(f.answers) == 0 {
		return "esc"
	}
	a := f.answers[0]
	f.answers = f.answers[1:]
	return a
}

func (f *fakeTerm) Menu(title string, items []string, sel int, hint, extra string) (int, rune) {
	f.titles = append(f.titles, title)
	f.menus = append(f.menus, items)
	f.sels = append(f.sels, sel)
	a := f.next()
	if a == "esc" {
		return -1, 0
	}
	if len(a) == 1 && a[0] >= 'A' && a[0] <= 'Z' {
		return -1, rune(a[0])
	}
	var n int
	fmt.Sscan(a, &n)
	return n - 1, 0
}
func (f *fakeTerm) Prompt(text string) string {
	a := f.next()
	f.printed = append(f.printed, "?"+text)
	return a
}
func (f *fakeTerm) Key() rune                { return rune(f.next()[0]) }
func (f *fakeTerm) Print(color, text string) { f.printed = append(f.printed, text) }

func app(t *testing.T, answers ...string) (*App, *fakeTerm) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	ft := &fakeTerm{answers: answers}
	return &App{T: ft, P: p, Cwd: filepath.Join(uh, "proj"), Installed: func() []string { return []string{"claude", "codex"} }, Now: time.Now}, ft
}

func TestPickAccountFolderRule(t *testing.T) {
	a, ft := app(t, "2")
	work, _ := accounts.Add(a.P, "work", "claude")
	accounts.Bind(a.P, "work", a.Cwd)
	got, ok := a.PickAccount("Claude account", "main", true)
	if !ok || got.Name != "work" {
		t.Fatalf("got %+v", got)
	}
	items := ft.menus[0]
	if len(items) != 3 || !strings.HasSuffix(items[1], "<- this folder") || items[2] != "+ add account" {
		t.Fatalf("items %q", items)
	}
	_ = work
}

func TestManageAddCodexAccount(t *testing.T) {
	a, ft := app(t, "M", "1", "cx", "2")
	os.MkdirAll(filepath.Join(a.P.UserHome, ".codex"), 0o755)
	got, ok := a.PickAccount("Claude account", "", true)
	if !ok || got.Name != "cx" || got.Agent != "codex" || got.Dir != filepath.Join(a.P.UserHome, ".codex") {
		t.Fatalf("got %+v %v", got, ok)
	}
	if ft.titles[1] != "Manage accounts" || ft.titles[2] != "Which coding agent is 'cx' for?" {
		t.Fatalf("titles %q", ft.titles)
	}
}

func TestAddRetriesBadName(t *testing.T) {
	a, ft := app(t, "!!!", "main", "new1", "1")
	acc, ok := a.AddFlow()
	if !ok || acc.Name != "new1" || acc.Agent != "claude" {
		t.Fatalf("got %+v", acc)
	}
	joined := strings.Join(ft.printed, "|")
	if !strings.Contains(joined, "Use letters or numbers.") || !strings.Contains(joined, "'main' already exists.") {
		t.Fatalf("printed %q", ft.printed)
	}
	if _, err := os.Lstat(filepath.Join(acc.Dir, "projects")); err != nil {
		t.Fatal("new Claude account not linked to the shared folders")
	}
}

func TestDeleteConfirmKeepsToolHome(t *testing.T) {
	a, _ := app(t, "3", "2", "y", "3", "2", "y", "8") // delete work, then cx (now item 2), back
	os.MkdirAll(filepath.Join(a.P.UserHome, ".codex"), 0o755)
	work, _ := accounts.Add(a.P, "work", "claude")
	accounts.Add(a.P, "cx", "codex")
	os.MkdirAll(work.Dir, 0o755)
	a.Manage()
	list, _ := accounts.Load(a.P)
	if len(list) != 1 {
		t.Fatalf("left %+v", list)
	}
	if _, err := os.Stat(work.Dir); !os.IsNotExist(err) {
		t.Fatal("work folder not deleted")
	}
	if _, err := os.Stat(filepath.Join(a.P.UserHome, ".codex")); err != nil {
		t.Fatal("codex's own folder deleted")
	}
}

func TestRenameMovesSnapshotAndLast(t *testing.T) {
	a, _ := app(t, "2", "2", "job", "8")
	accounts.Add(a.P, "work", "claude")
	accounts.WriteLast(a.P, "work")
	os.MkdirAll(filepath.Join(a.P.BatonHome, "usage"), 0o755)
	os.WriteFile(filepath.Join(a.P.BatonHome, "usage", "work.json"), []byte("{}"), 0o644)
	a.Manage()
	if accounts.ReadLast(a.P) != "job" {
		t.Fatal("last.txt not updated")
	}
	if _, err := os.Stat(filepath.Join(a.P.BatonHome, "usage", "job.json")); err != nil {
		t.Fatal("usage snapshot not moved")
	}
}

func TestDefaultsFlow(t *testing.T) {
	a, _ := app(t, "6", "1", "opus", "4", "8")
	a.Manage()
	list, _ := accounts.Load(a.P)
	if list[0].Model != "opus" || list[0].Effort != "high" {
		t.Fatalf("got %+v", list[0])
	}
}

func TestPickChatItems(t *testing.T) {
	a, ft := app(t, "1")
	dir := claude.ProjectDir(a.P, a.Cwd)
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(`{"type":"user"}`+"\n"+`{"type":"ai-title","aiTitle":"Login page"}`), 0o644)
	old := time.Now().Add(-3 * time.Hour)
	os.WriteFile(filepath.Join(dir, "s2.jsonl"), []byte(`{"type":"user"}`+"\n"+`{"type":"ai-title","aiTitle":"Older"}`), 0o644)
	os.Chtimes(filepath.Join(dir, "s2.jsonl"), old, old)
	c, ok := a.PickChat("s1", true, "codex (cx)")
	items := ft.menus[0]
	if !ok || c.Mode != "handoff" || len(c.Args) != 2 {
		t.Fatalf("choice %+v", c)
	}
	want0 := "Continue with handoff from codex (cx) (new chat)"
	if items[0] != want0 || items[1] != "Continue this chat (best guess):  Login page" || items[2] != "New chat" ||
		!strings.HasPrefix(items[3], "Older") || !strings.Contains(items[3], "3h ago") || items[len(items)-1] != "Older chats... (Claude's full list)" {
		t.Fatalf("items %q", items)
	}
}

func TestPickAgentChatAndPassBaton(t *testing.T) {
	a, ft := app(t, "3", "s")
	mode, ok := a.PickAgentChat(accounts.Account{Name: "cx", Agent: "codex"}, "")
	if !ok || mode != "pick" || ft.menus[0][1] != "Continue last codex chat" {
		t.Fatalf("mode %s items %q", mode, ft.menus[0])
	}
	if !a.PassBaton() {
		t.Fatal("s should pass the baton")
	}
}

func TestStartFromAnotherToolsChat(t *testing.T) {
	a, ft := app(t, "4", "1", "3", "1")
	cxHome := filepath.Join(a.P.UserHome, ".codex")
	cx := accounts.Account{Name: "cx", Dir: cxHome, Agent: "codex"}
	main := accounts.Account{Name: "main", Agent: "claude"}
	accounts.Save(a.P, []accounts.Account{main, cx})
	dir := claude.ProjectDir(a.P, a.Cwd)
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "c1.jsonl"), []byte(`{"type":"user"}`+"\n"+`{"type":"ai-title","aiTitle":"Login page"}`), 0o644)
	sess := filepath.Join(cxHome, "sessions", "2026", "12", "06")
	os.MkdirAll(sess, 0o755)
	os.WriteFile(filepath.Join(sess, "rollout-2026-12-06T10-00-00-x1.jsonl"), []byte(strings.Join([]string{
		`{"type":"session_meta","payload":{"id":"x1","cwd":"` + strings.ReplaceAll(a.Cwd, `\`, `\\`) + `"}}`,
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"add a\n  signup button"}]}}}`,
	}, "\n")), 0o644)

	// Codex start menu: item 4 continues another tool's chat; the picker offers Claude's chat, not Codex's own.
	a.cur = cx
	if mode, ok := a.PickAgentChat(cx, ""); !ok || mode != "other" {
		t.Fatalf("mode %q items %q", mode, ft.menus[0])
	}
	src, id, ok := a.PickOtherChat(cx)
	if !ok || src.Name != "main" || id != "c1" || !strings.Contains(ft.menus[1][0], "Login page") || len(ft.menus[1]) != 1 {
		t.Fatalf("picked %v %q, items %q", src, id, ft.menus[1])
	}
	// Claude start menu: the item sits before "Older chats..."; the picker offers Codex's chat.
	a.cur = main
	c, ok := a.PickChat("", false, "")
	if !ok || c.Mode != "other" || ft.menus[2][2] != "Continue a chat from another tool..." {
		t.Fatalf("choice %+v items %q", c, ft.menus[2])
	}
	src, id, ok = a.PickOtherChat(main)
	if !ok || src.Name != "cx" || id != "x1" {
		t.Fatalf("picked %v %q, items %q", src, id, ft.menus[3])
	}
	if !strings.Contains(ft.menus[3][0], "add a signup button") || strings.ContainsAny(ft.menus[3][0], "\r\n") {
		t.Fatalf("an untitled chat's request must show on one line: %q", ft.menus[3][0])
	}
}

// snap writes a usage snapshot (and optional 5h history) for an account, as the status line would.
func snap(t *testing.T, a *App, name string, used float64, resetsIn, age time.Duration, history ...float64) {
	t.Helper()
	now := a.Now()
	dir := filepath.Dir(claude.SnapshotFile(a.P, name))
	os.MkdirAll(dir, 0o755)
	body := fmt.Sprintf(`{"five_hour":{"used_percentage":%v,"resets_at":%d},"updatedAt":%d}`, used, now.Add(resetsIn).Unix(), now.Add(-age).UnixMilli())
	if err := os.WriteFile(claude.SnapshotFile(a.P, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for i, v := range history { // one point every 10 minutes, the last one now
		ts := now.Add(-time.Duration(len(history)-1-i) * 10 * time.Minute).UnixMilli()
		lines = append(lines, fmt.Sprintf(`{"t":%d,"f":%v,"s":-1}`, ts, v))
	}
	if len(lines) > 0 {
		os.WriteFile(filepath.Join(dir, name+".history.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}
}

func TestAccountUsage(t *testing.T) {
	a, _ := app(t)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }
	snap(t, a, "low", 31, 2*time.Hour+10*time.Minute, 5*time.Minute)
	snap(t, a, "mid", 60, 3*time.Hour, 0)
	snap(t, a, "hot", 88, 4*time.Hour, 0, 70, 76, 82, 88) // +36%/h: the limit comes before the reset
	snap(t, a, "old", 40, 3*time.Hour, 3*time.Hour)
	snap(t, a, "done", 95, -time.Minute, 2*time.Hour) // window already reset
	for _, c := range []struct{ name, agent, text, color string }{
		{"low", "claude", "██░░░░  31%  resets in 2h 10m", green},
		{"mid", "claude", "████░░  60%  resets in 3h 0m", yellow},
		{"hot", "claude", "█████░  88%  limit in 20m", red},
		{"old", "claude", "██░░░░  40%  resets in 3h 0m, data from 3h ago", gray},
		{"done", "claude", "░░░░░░   0%  reset", green},
		{"none", "claude", "", ""},
		{"low", "codex", "", ""},
	} {
		text, color := a.usage(accounts.Account{Name: c.name, Agent: c.agent})
		if text != c.text || color != c.color {
			t.Errorf("%s/%s: got %q %q, want %q %q", c.name, c.agent, text, color, c.text, c.color)
		}
	}
}

func TestAccountUsageOddData(t *testing.T) {
	a, _ := app(t)
	t0 := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return t0 }
	snap(t, a, "neg", -10, time.Hour, 0) // the status line keeps what Claude sends
	if text, _ := a.usage(accounts.Account{Name: "neg", Agent: "claude"}); text != "" {
		t.Fatalf("negative usage shown as %q", text)
	}
	snap(t, a, "edge", 95, time.Minute, 0)
	calls := 0
	a.Now = func() time.Time { calls++; return t0.Add(time.Duration(calls-1) * 2 * time.Minute) } // the reset falls between two readings
	if text, _ := a.usage(accounts.Account{Name: "edge", Agent: "claude"}); text != "██████  95%  resets in 1m" {
		t.Fatalf("got %q: one row must use one clock reading", text)
	}
}

func TestAccountMenuShowsUsage(t *testing.T) {
	a, ft := app(t)
	accounts.Add(a.P, "work", "claude")
	accounts.Bind(a.P, "work", a.Cwd)
	snap(t, a, "work", 31, time.Hour, 0)
	a.PickAccount("Claude account", "", true)
	items := ft.menus[0]
	if !strings.Contains(items[1], "31%  resets in") || !strings.HasSuffix(items[1], "<- this folder") || strings.Contains(items[0], "%") {
		t.Fatalf("items %q", items)
	}
	if i, j := strings.Index(items[0], "(not logged in)"), strings.Index(items[1], "██"); j < i+len("(not logged in)") {
		t.Fatalf("usage should start after the longest label: %q", items)
	}
}

func TestPickNextPreselectsMostHeadroom(t *testing.T) {
	a, ft := app(t)
	for _, n := range []string{"busy", "cx", "free", "nodata"} {
		agent := "claude"
		if n == "cx" {
			agent = "codex"
		}
		accounts.Add(a.P, n, agent)
	}
	snap(t, a, "main", 5, time.Hour, 0) // the current account never counts
	snap(t, a, "busy", 70, time.Hour, 0)
	snap(t, a, "free", 20, time.Hour, 0)
	a.PickNext(accounts.Account{Name: "main", Agent: "claude"})
	list, _ := accounts.Load(a.P)
	if got := list[ft.sels[0]].Name; got != "free" {
		t.Fatalf("preselected %q, want free", got)
	}
	// no usage data for anyone else: the first other account, as before
	a2, ft2 := app(t)
	accounts.Add(a2.P, "work", "claude")
	a2.PickNext(accounts.Account{Name: "main", Agent: "claude"})
	if ft2.sels[0] != 1 {
		t.Fatalf("preselected %d, want 1", ft2.sels[0])
	}
}
