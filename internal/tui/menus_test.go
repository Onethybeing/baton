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
