package accounts

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func dirExists(d string) bool { st, err := os.Stat(d); return err == nil && st.IsDir() }

func TestAddDirRules(t *testing.T) {
	p := testPaths(t)
	cx, err := Add(p, "cx", "codex")
	if err != nil || cx.Dir != filepath.Join(p.UserHome, ".codex") {
		t.Fatalf("first codex: %+v %v", cx, err)
	}
	cx2, _ := Add(p, "cx2", "codex")
	if cx2.Dir != filepath.Join(p.UserHome, ".codex-cx2") {
		t.Fatalf("second codex: %s", cx2.Dir)
	}
	w, _ := Add(p, "work", "claude")
	if w.Dir != filepath.Join(p.UserHome, ".claude-work") {
		t.Fatalf("claude: %s", w.Dir)
	}
	// rename frees the name, but the old folder is still used -> new account gets -2
	if err := Rename(p, "work", "job"); err != nil {
		t.Fatal(err)
	}
	w2, _ := Add(p, "work", "claude")
	if w2.Dir != filepath.Join(p.UserHome, ".claude-work-2") {
		t.Fatalf("after rename: %s", w2.Dir)
	}
	// a folder already on disk is skipped too
	os.MkdirAll(filepath.Join(p.UserHome, ".claude-new"), 0o755)
	n, _ := Add(p, "new", "claude")
	if n.Dir != filepath.Join(p.UserHome, ".claude-new-2") {
		t.Fatalf("existing folder: %s", n.Dir)
	}
	if _, err := Add(p, "WORK", "claude"); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if _, err := Add(p, "z", "no-such-agent"); err == nil {
		t.Fatal("unknown agent accepted")
	}
}

func TestNameValidation(t *testing.T) {
	cases := map[string]string{"My Work!": "mywork", "a_b-c": "a_b-c", "ÄÖ": "", strings.Repeat("a", 40): strings.Repeat("a", 32)}
	for in, want := range cases {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
	p := testPaths(t)
	if _, err := Add(p, "!!!", "claude"); err == nil || !strings.Contains(err.Error(), "letters or numbers") {
		t.Fatalf("got %v", err)
	}
}

func TestRemoveKeepsToolHome(t *testing.T) {
	p := testPaths(t)
	os.MkdirAll(filepath.Join(p.UserHome, ".codex"), 0o755)
	Add(p, "cx", "codex")
	w, _ := Add(p, "work", "claude")
	kept, del, err := Remove(p, "cx")
	if err != nil || del != "" || kept != filepath.Join(p.UserHome, ".codex") {
		t.Fatalf("kept %q del %q err %v", kept, del, err)
	}
	if !dirExists(filepath.Join(p.UserHome, ".codex")) {
		t.Fatal("tool home was deleted")
	}
	if _, del, _ := Remove(p, "work"); del != w.Dir {
		t.Fatalf("work folder to delete = %q", del)
	}
	if _, _, err := Remove(p, "main"); err == nil {
		t.Fatal("main account removed")
	}
	accs, _ := Load(p)
	if len(accs) != 1 {
		t.Fatalf("left: %+v", accs)
	}
}

func TestBindAndFolderAccountDeepest(t *testing.T) {
	p := testPaths(t)
	Add(p, "work", "claude")
	root := filepath.Join(p.UserHome, "code")
	deep := filepath.Join(root, "proj")
	if err := Bind(p, "main", root); err != nil {
		t.Fatal(err)
	}
	Bind(p, "work", deep)
	accs, _ := Load(p)
	if a, ok := FolderAccount(accs, filepath.Join(deep, "src")); !ok || a.Name != "work" {
		t.Fatalf("deepest rule: %+v %v", a, ok)
	}
	if a, ok := FolderAccount(accs, filepath.Join(root, "other")); !ok || a.Name != "main" {
		t.Fatalf("outer rule: %+v", a)
	}
	if _, ok := FolderAccount(accs, root+"x"); ok {
		t.Fatal("prefix without separator matched")
	}
	if runtime.GOOS == "windows" {
		if a, ok := FolderAccount(accs, strings.ToUpper(deep)); !ok || a.Name != "work" {
			t.Fatal("case-insensitive match failed on Windows")
		}
	}
	// binding the same folder to another account moves it
	Bind(p, "main", deep)
	accs, _ = Load(p)
	if a, _ := FolderAccount(accs, deep); a.Name != "main" {
		t.Fatal("rule not moved")
	}
	removed, _ := Unbind(p, filepath.Join(deep, "src")) // every rule covering the folder (root and proj), as accounts.js
	if len(removed) != 2 {
		t.Fatalf("unbind removed %v", removed)
	}
}

func TestSetDefaults(t *testing.T) {
	p := testPaths(t)
	if err := SetDefaults(p, "main", "opus", "high"); err != nil {
		t.Fatal(err)
	}
	if err := SetDefaults(p, "main", "=", "-"); err != nil {
		t.Fatal(err)
	}
	accs, _ := Load(p)
	if accs[0].Model != "opus" || accs[0].Effort != "" {
		t.Fatalf("got %+v", accs[0])
	}
	if SetDefaults(p, "main", "bad model", "") == nil || SetDefaults(p, "main", "", "huge") == nil {
		t.Fatal("invalid values accepted")
	}
}

func TestLabel(t *testing.T) {
	p := testPaths(t)
	cx := Account{Name: "cx", Agent: "codex", Model: "o3"}
	if got := Label(p, cx, ""); got != "cx           [codex]  [o3]" {
		t.Fatalf("got %q", got)
	}
	if got := Label(p, Account{Name: "main", Agent: "claude"}, " <- this folder"); got != "main         (not logged in) <- this folder" {
		t.Fatalf("got %q", got)
	}
}

func TestAddGeminiAccounts(t *testing.T) {
	p := testPaths(t)
	g, _ := Add(p, "gm", "gemini")
	if g.Dir != filepath.Join(p.UserHome, ".gemini") {
		t.Fatalf("first gemini: %s", g.Dir)
	}
	g2, _ := Add(p, "gm2", "gemini")
	if g2.Dir != filepath.Join(p.UserHome, ".gemini-gm2", ".gemini") {
		t.Fatalf("second gemini: %s (GEMINI_CLI_HOME points at the folder that holds .gemini)", g2.Dir)
	}
	os.MkdirAll(g.Dir, 0o755)
	if kept, _, _ := Remove(p, "gm"); kept != g.Dir {
		t.Fatalf("gemini's own folder must be kept, got %q", kept)
	}
}

func TestAddGeminiAfterRenameGetsItsOwnFolder(t *testing.T) {
	p := testPaths(t)
	Add(p, "gm", "gemini")
	w, _ := Add(p, "work", "gemini")
	Rename(p, "work", "job")
	w2, _ := Add(p, "work", "gemini")
	if w2.Dir == w.Dir {
		t.Fatalf("two accounts share %s", w.Dir)
	}
	if w2.Dir != filepath.Join(p.UserHome, ".gemini-work-2", ".gemini") {
		t.Fatalf("got %s", w2.Dir)
	}
}

func TestAddOpenCodeAccounts(t *testing.T) {
	p := testPaths(t)
	t.Setenv("XDG_DATA_HOME", "")
	a, _ := Add(p, "oc", "opencode")
	if a.Dir != filepath.Join(p.UserHome, ".local", "share", "opencode") {
		t.Fatalf("first: %s", a.Dir)
	}
	b, _ := Add(p, "oc2", "opencode")
	if b.Dir != filepath.Join(p.UserHome, ".opencode-oc2", "opencode") {
		t.Fatalf("second: %s (XDG_DATA_HOME holds the opencode folder)", b.Dir)
	}
}

func TestAddOpenCodeHonorsXDGDataHome(t *testing.T) {
	p := testPaths(t)
	xdg := filepath.Join(p.UserHome, "xdg")
	t.Setenv("XDG_DATA_HOME", xdg)
	if a, _ := Add(p, "oc", "opencode"); a.Dir != filepath.Join(xdg, "opencode") {
		t.Fatalf("first account: %s", a.Dir)
	}
}

func TestRemoveKeepsOpenCodeXDGFolder(t *testing.T) {
	p := testPaths(t)
	xdg := filepath.Join(p.UserHome, "xdg")
	t.Setenv("XDG_DATA_HOME", xdg)
	a, _ := Add(p, "oc", "opencode")
	if kept, del, _ := Remove(p, "oc"); kept != a.Dir || del != "" {
		t.Fatalf("OpenCode's own data folder must be kept: kept %q delete %q", kept, del)
	}
	if !IsToolDir(p, filepath.Join(xdg, "opencode")) {
		t.Fatal("not recognised as a tool's own folder")
	}
}
