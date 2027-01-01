package share

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/paths"
)

func setup(t *testing.T, home string) (paths.Paths, string) {
	t.Helper()
	p := paths.Paths{BatonHome: filepath.Join(home, ".baton"), UserHome: home, ClaudeMain: filepath.Join(home, ".claude")}
	return p, filepath.Join(home, ".claude-work")
}

func TestSyncCreatesLinks(t *testing.T) {
	p, dir := setup(t, t.TempDir())
	if _, err := Sync(p, dir); err != nil {
		t.Fatal(err)
	}
	for _, d := range Dirs {
		if !IsLink(filepath.Join(dir, d)) {
			t.Fatalf("%s is not a link", d)
		}
	}
	os.WriteFile(filepath.Join(dir, "projects", "chat.jsonl"), []byte("x"), 0o644)
	if _, err := os.Stat(filepath.Join(p.ClaudeMain, "projects", "chat.jsonl")); err != nil {
		t.Fatal("file written through the account did not appear in main")
	}
	if _, err := Sync(p, dir); err != nil { // second run is a no-op
		t.Fatal(err)
	}
}

func TestSyncSkipsNonEmptyFolder(t *testing.T) {
	p, dir := setup(t, t.TempDir())
	os.MkdirAll(filepath.Join(dir, "skills"), 0o755)
	os.WriteFile(filepath.Join(dir, "skills", "mine.md"), []byte("own"), 0o644)
	notes, err := Sync(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	if IsLink(filepath.Join(dir, "skills")) || len(notes) != 1 || !strings.Contains(notes[0], "has its own files, not linking it") {
		t.Fatalf("notes %v", notes)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "skills", "mine.md")); string(b) != "own" {
		t.Fatal("own file touched")
	}
}

func TestNewestWins(t *testing.T) {
	p, dir := setup(t, t.TempDir())
	os.MkdirAll(p.ClaudeMain, 0o755)
	os.MkdirAll(dir, 0o755)
	main, acc := filepath.Join(p.ClaudeMain, "settings.json"), filepath.Join(dir, "settings.json")
	old, newer := time.Now().Add(-time.Hour), time.Now()
	os.WriteFile(main, []byte("main"), 0o644)
	os.WriteFile(acc, []byte("acc"), 0o644)
	os.Chtimes(main, old, old)
	os.Chtimes(acc, newer, newer)
	Sync(p, dir)
	if b, _ := os.ReadFile(main); string(b) != "acc" {
		t.Fatalf("account -> main failed: %s", b)
	}
	os.WriteFile(main, []byte("main2"), 0o644)
	later := time.Now().Add(time.Hour)
	os.Chtimes(main, later, later)
	Sync(p, dir)
	if b, _ := os.ReadFile(acc); string(b) != "main2" {
		t.Fatalf("main -> account failed: %s", b)
	}
	// only one side exists: copied over
	os.WriteFile(filepath.Join(p.ClaudeMain, "CLAUDE.md"), []byte("rules"), 0o644)
	Sync(p, dir)
	if b, _ := os.ReadFile(filepath.Join(dir, "CLAUDE.md")); string(b) != "rules" {
		t.Fatal("CLAUDE.md not copied")
	}
}

func TestRemoveAccountDirNeverTouchesTarget(t *testing.T) {
	p, dir := setup(t, t.TempDir())
	Sync(p, dir)
	os.WriteFile(filepath.Join(p.ClaudeMain, "projects", "keep.jsonl"), []byte("x"), 0o644)
	if err := RemoveAccountDir(p, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("account folder still there")
	}
	if _, err := os.Stat(filepath.Join(p.ClaudeMain, "projects", "keep.jsonl")); err != nil {
		t.Fatal("main's files were deleted through the link")
	}
}

func TestRemoveAccountDirRefusesProtected(t *testing.T) {
	p, _ := setup(t, t.TempDir())
	for _, d := range []string{p.ClaudeMain, filepath.Join(p.UserHome, ".codex"), filepath.Join(p.UserHome, ".copilot"), p.UserHome, ""} {
		os.MkdirAll(d, 0o755)
		if err := RemoveAccountDir(p, d); err == nil && d != "" {
			t.Fatalf("removed protected folder %s", d)
		}
		if d != "" {
			if _, err := os.Stat(d); err != nil {
				t.Fatalf("%s is gone", d)
			}
		}
	}
}

func TestPathsWithApostropheAndUnicode(t *testing.T) {
	home := filepath.Join(t.TempDir(), "O'Brien Ö & 100%")
	p, dir := setup(t, home)
	if _, err := Sync(p, dir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "agents", "a.md"), []byte("x"), 0o644)
	if _, err := os.Stat(filepath.Join(p.ClaudeMain, "agents", "a.md")); err != nil {
		t.Fatal("link with special characters in the path does not work")
	}
	if err := RemoveAccountDir(p, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.ClaudeMain, "agents", "a.md")); err != nil {
		t.Fatal("target touched")
	}
}

func TestSeparateAccountSharesNothing(t *testing.T) {
	p, dir := setup(t, t.TempDir())
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "work", Dir: dir, Agent: "claude"}})
	if _, err := Sync(p, dir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(p.ClaudeMain, "projects", "keep.jsonl"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(p.ClaudeMain, "settings.json"), []byte(`{"a":1}`), 0o644)
	accounts.SetSeparate(p, "work", true)
	if err := Unlink(p, dir); err != nil {
		t.Fatal(err)
	}
	for _, d := range Dirs {
		if IsLink(filepath.Join(dir, d)) {
			t.Fatalf("%s still linked", d)
		}
	}
	if _, err := os.Stat(filepath.Join(p.ClaudeMain, "projects", "keep.jsonl")); err != nil {
		t.Fatal("unlinking deleted shared data")
	}
	Sync(p, dir) // a separate account is left alone
	if IsLink(filepath.Join(dir, "projects")) {
		t.Fatal("linked again")
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); err == nil {
		t.Fatal("settings were copied into a separate account")
	}
}

func TestChatPathsFollowsLocalProjects(t *testing.T) {
	p, dir := setup(t, t.TempDir())
	acc := accounts.Account{Name: "work", Dir: dir, Agent: "claude"}
	Sync(p, dir)
	if ChatPaths(p, acc).ClaudeMain != p.ClaudeMain {
		t.Fatal("a linked account reads the shared chats")
	}
	os.Remove(filepath.Join(dir, "projects")) // was separate for a while: its own projects folder
	os.MkdirAll(filepath.Join(dir, "projects", "x"), 0o755)
	if ChatPaths(p, acc).ClaudeMain != dir {
		t.Fatal("menu and Claude must read the same chats")
	}
	acc.Separate = true
	os.RemoveAll(filepath.Join(dir, "projects"))
	if ChatPaths(p, acc).ClaudeMain != dir {
		t.Fatal("a separate account reads its own chats")
	}
}

func TestSyncStopsWhenAccountsUnreadable(t *testing.T) {
	p, dir := setup(t, t.TempDir())
	os.MkdirAll(filepath.Join(p.BatonHome, "accounts.json"), 0o755) // unreadable
	os.MkdirAll(p.ClaudeMain, 0o755)
	os.WriteFile(filepath.Join(p.ClaudeMain, "settings.json"), []byte("{}"), 0o644)
	if _, err := Sync(p, dir); err == nil {
		t.Fatal("must not share when it cannot tell whether the account is separate")
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); err == nil {
		t.Fatal("settings copied anyway")
	}
}

func TestRemoveAccountDirRefusesOpenCodeXDGFolder(t *testing.T) {
	p, _ := setup(t, t.TempDir())
	xdg := filepath.Join(p.UserHome, "xdg")
	t.Setenv("XDG_DATA_HOME", xdg)
	dir := filepath.Join(xdg, "opencode")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "opencode.db"), []byte("x"), 0o644)
	if err := RemoveAccountDir(p, dir); err == nil {
		t.Fatal("deleted OpenCode's own data folder")
	}
	if _, err := os.Stat(filepath.Join(dir, "opencode.db")); err != nil {
		t.Fatal("data gone")
	}
}

func TestSyncLinksRulesAndOutputStyles(t *testing.T) {
	// Claude Code 2.1.339: with CLAUDE_CONFIG_DIR set, ~/.claude/rules stops loading unless linked.
	p, dir := setup(t, t.TempDir())
	if _, err := Sync(p, dir); err != nil {
		t.Fatal(err)
	}
	for _, d := range Dirs { // each link must lead to the main account's folder, not just exist
		if err := os.WriteFile(filepath.Join(dir, d, "probe.md"), []byte("x"), 0o644); err != nil {
			t.Fatalf("%s: %v", d, err)
		}
		if _, err := os.Stat(filepath.Join(p.ClaudeMain, d, "probe.md")); err != nil {
			t.Errorf("%s is not shared with the main account", d)
		}
	}
}

func TestUnlinkKeepsLinksThatPointElsewhere(t *testing.T) {
	p, dir := setup(t, t.TempDir())
	own := filepath.Join(t.TempDir(), "my-rules")
	os.MkdirAll(own, 0o755)
	os.MkdirAll(dir, 0o755)
	if err := link(own, filepath.Join(dir, "rules")); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(p, dir); err != nil {
		t.Fatal(err)
	}
	if err := Unlink(p, dir); err != nil {
		t.Fatal(err)
	}
	if !IsLink(filepath.Join(dir, "rules")) {
		t.Error("separating removed the user's own rules link")
	}
	if IsLink(filepath.Join(dir, "projects")) {
		t.Error("shared projects link was not removed")
	}
}

func TestChatPathsFollowsWhereProjectsLeads(t *testing.T) {
	p, dir := setup(t, t.TempDir())
	acc := accounts.Account{Name: "work", Dir: dir}
	if _, err := Sync(p, dir); err != nil {
		t.Fatal(err)
	}
	if got := ChatPaths(p, acc).ClaudeMain; got != p.ClaudeMain {
		t.Fatalf("linked to main: chats are main's, got %s", got)
	}
	// the user pointed projects at a folder of their own: those chats are not main's
	own := filepath.Join(t.TempDir(), "my-projects")
	os.MkdirAll(own, 0o755)
	os.Remove(filepath.Join(dir, "projects"))
	if err := link(own, filepath.Join(dir, "projects")); err != nil {
		t.Fatal(err)
	}
	if got := ChatPaths(p, acc).ClaudeMain; got != dir {
		t.Fatalf("projects links elsewhere: chats are the account's own, got %s", got)
	}
}
