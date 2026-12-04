package accounts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Onethybeing/baton/internal/paths"
)

func testPaths(t *testing.T) paths.Paths {
	t.Helper()
	uh := t.TempDir()
	return paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
}

func writeFile(t *testing.T, path, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadPS51File(t *testing.T) {
	p := testPaths(t)
	b, _ := os.ReadFile("testdata/ps51.json")
	writeFile(t, filepath.Join(p.BatonHome, "accounts.json"), string(b))
	accs, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(accs) != 1 || accs[0].Name != "O'Brien" || accs[0].Agent != "claude" || accs[0].Folders == nil || len(accs[0].Folders) != 0 {
		t.Fatalf("got %+v", accs)
	}
	// re-saved in the current format (it had no "agent" key)
	saved, _ := os.ReadFile(filepath.Join(p.BatonHome, "accounts.json"))
	if !strings.Contains(string(saved), `"agent": "claude"`) || strings.HasPrefix(string(saved), "\xEF\xBB\xBF") {
		t.Fatalf("not re-saved cleanly: %q", saved)
	}
}

func TestLoadFlattensValueWrapperAndDedupes(t *testing.T) {
	p := testPaths(t)
	writeFile(t, filepath.Join(p.BatonHome, "accounts.json"),
		`{"value": [{"name": "work", "dir": "D:\\w"}, {"name": "Work", "dir": "x"}, {"name": " "}]}`)
	accs, _ := Load(p)
	if len(accs) != 2 || accs[0].Name != "main" || accs[1].Name != "work" || accs[1].Dir != `D:\w` {
		t.Fatalf("got %+v", accs)
	}
}

func TestLoadRecoversDamagedFile(t *testing.T) {
	p := testPaths(t)
	writeFile(t, filepath.Join(p.BatonHome, "accounts.json"),
		`[ {"name": "main", "dir": "", "agent": "claude"}, {"name": "work", "dir": "C:\\Users\\x\\.claude-work", "model": BROKEN} ,,`)
	accs, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(accs) != 2 || accs[1].Name != "work" || accs[1].Dir != `C:\Users\x\.claude-work` {
		t.Fatalf("got %+v", accs)
	}
	if m, _ := filepath.Glob(filepath.Join(p.BatonHome, "accounts.broken-*.json")); len(m) != 1 {
		t.Fatalf("broken copy not kept: %v", m)
	}
	var check []map[string]any
	b, _ := os.ReadFile(filepath.Join(p.BatonHome, "accounts.json"))
	if json.Unmarshal(b, &check) != nil || len(check) != 2 {
		t.Fatalf("not saved back: %s", b)
	}
}

func TestLoadMissingFileCreatesMain(t *testing.T) {
	p := testPaths(t)
	accs, err := Load(p)
	if err != nil || len(accs) != 1 || accs[0].Name != "main" || accs[0].Dir != "" {
		t.Fatalf("got %+v %v", accs, err)
	}
}

func TestSaveFormat(t *testing.T) {
	p := testPaths(t)
	accs := []Account{
		{Name: "main", Folders: []string{}, Agent: "claude"},
		{Name: "o'brien", Dir: `C:\Users\Ö\.claude-x`, Model: "opus", Effort: "high", Folders: []string{`D:\a`, `D:\b`}, Agent: "claude"},
		{Name: "cx", Dir: "/home/u/.codex", Folders: nil, Agent: "codex"},
	}
	if err := Save(p, accs); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(p.BatonHome, "accounts.json"))
	want := "[\n" +
		`  {"name": "main", "dir": "", "model": "", "effort": "", "folders": [], "agent": "claude"},` + "\n" +
		`  {"name": "o'brien", "dir": "C:\\Users\\Ö\\.claude-x", "model": "opus", "effort": "high", "folders": ["D:\\a", "D:\\b"], "agent": "claude"},` + "\n" +
		`  {"name": "cx", "dir": "/home/u/.codex", "model": "", "effort": "", "folders": [], "agent": "codex"}` + "\n]\n"
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestConcurrentSave(t *testing.T) {
	p := testPaths(t)
	var wg sync.WaitGroup
	for g := 0; g < 2; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if err := Save(p, []Account{{Name: "main", Agent: "claude"}, {Name: "a", Dir: strings.Repeat("x", 100*(g+1)), Agent: "claude"}}); err != nil {
					t.Error(err)
				}
			}
		}(g)
	}
	wg.Wait()
	accs, err := Load(p)
	if err != nil || len(accs) != 2 {
		t.Fatalf("final list invalid: %+v %v", accs, err)
	}
	if m, _ := filepath.Glob(filepath.Join(p.BatonHome, "accounts.broken-*.json")); len(m) != 0 {
		t.Fatal("a concurrent save produced a damaged file")
	}
}

func TestLastRoundTrip(t *testing.T) {
	p := testPaths(t)
	if ReadLast(p) != "" {
		t.Fatal("expected empty")
	}
	WriteLast(p, "work")
	if ReadLast(p) != "work" {
		t.Fatal("last not saved")
	}
}

func TestRawReadsWithoutWriting(t *testing.T) {
	p := testPaths(t)
	f := filepath.Join(p.BatonHome, "accounts.json")
	writeFile(t, f, `{"value": [{"name": "work", "dir": "X"}]}`)
	before, _ := os.ReadFile(f)
	accs := Raw(p)
	after, _ := os.ReadFile(f)
	if len(accs) != 1 || accs[0].Name != "work" || string(before) != string(after) {
		t.Fatalf("got %+v; file changed: %v", accs, string(before) != string(after))
	}
	if Raw(testPaths(t)) != nil {
		t.Fatal("missing file should give nil")
	}
}

func TestSeparateFlag(t *testing.T) {
	p := testPaths(t)
	Save(p, []Account{{Name: "main", Agent: "claude"}, {Name: "work", Dir: filepath.Join(p.UserHome, ".claude-work"), Agent: "claude"}, {Name: "cx", Dir: "X", Agent: "codex"}})
	raw, _ := os.ReadFile(filepath.Join(p.BatonHome, "accounts.json"))
	if strings.Contains(string(raw), "separate") {
		t.Fatal("the file format must not change for accounts that are not separate")
	}
	if err := SetSeparate(p, "work", true); err != nil {
		t.Fatal(err)
	}
	list, _ := Load(p)
	if !list[1].Separate || list[0].Separate {
		t.Fatalf("got %+v", list)
	}
	if err := SetSeparate(p, "main", true); err == nil {
		t.Fatal("the main account holds the shared files; it cannot be separate")
	}
	if err := SetSeparate(p, "cx", true); err == nil {
		t.Fatal("only Claude accounts share files")
	}
	SetSeparate(p, "work", false)
	if list, _ := Load(p); list[1].Separate {
		t.Fatal("not turned off")
	}
}

func TestChatPaths(t *testing.T) {
	p := testPaths(t)
	w := Account{Name: "w", Dir: "/x/.claude-w", Agent: "claude"}
	if ChatPaths(p, w).ClaudeMain != p.ClaudeMain {
		t.Fatal("a sharing account reads the shared chats")
	}
	w.Separate = true
	if ChatPaths(p, w).ClaudeMain != w.Dir {
		t.Fatal("a separate account reads its own chats")
	}
}
