package live

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func session(t *testing.T, dir string, pid int, status, cwd, id string, updated time.Time) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"pid": pid, "sessionId": id, "cwd": cwd, "status": status, "name": "chat " + id, "updatedAt": updated.UnixMilli()})
	os.MkdirAll(filepath.Join(dir, "sessions"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "sessions", id+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRead(t *testing.T) {
	main, work := t.TempDir(), t.TempDir()
	now := time.Now()
	session(t, main, 1, "busy", "/src/app", "s1", now.Add(-time.Minute))
	session(t, main, 2, "waiting", "/src/api", "s2", now.Add(-3*time.Minute))
	session(t, work, 3, "idle", "/src/web", "s3", now.Add(-2*time.Minute))
	session(t, work, 4, "busy", "/src/gone", "s4", now) // process ended
	os.WriteFile(filepath.Join(main, "sessions", "s1.abc.key"), []byte("never read"), 0o600)
	os.WriteFile(filepath.Join(main, "sessions", "bad.json"), []byte("{"), 0o600)
	proj := filepath.Join(work, "projects", "-src-web")
	os.MkdirAll(proj, 0o755)
	os.WriteFile(filepath.Join(proj, "s3.jsonl"), []byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"AskUserQuestion","input":{}}]}}`+"\n"), 0o600)

	alive := func(pid int) bool { return pid != 4 }
	got := Read(map[string]string{"main": main, "work": work}, alive)
	if len(got) != 3 {
		t.Fatalf("sessions: %+v", got)
	}
	want := []struct{ id, state, account string }{{"s3", "asked you", "work"}, {"s2", "needs permission", "main"}, {"s1", "working", "main"}}
	for i, w := range want { // needing you first, then newest first
		if got[i].ID != w.id || got[i].State != w.state || got[i].Account != w.account {
			t.Fatalf("row %d: %+v, want %+v", i, got[i], w)
		}
	}
	if !got[0].NeedsYou || got[2].NeedsYou || got[2].Folder != "/src/app" {
		t.Fatalf("%+v", got)
	}
}

func TestAnsweredQuestion(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.jsonl")
	if err := os.WriteFile(p, []byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"AskUserQuestion"}]}}`+"\n"+
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"yes"}]}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if pendingQuestion(p) {
		t.Fatal("answered question counted as pending")
	}
}

func TestReadFolderWithGlobCharacters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "home[work]") // [ ] mean "one of" to filepath.Glob
	session(t, dir, 1, "idle", "/src/x", "s1", time.Now())
	proj := filepath.Join(dir, "projects", "-src-x")
	os.MkdirAll(proj, 0o755)
	if err := os.WriteFile(filepath.Join(proj, "s1.jsonl"), []byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"AskUserQuestion"}]}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := Read(map[string]string{"work": dir}, func(int) bool { return true })
	if len(got) != 1 || got[0].State != "asked you" {
		t.Fatalf("got %+v", got)
	}
}
