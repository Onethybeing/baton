package ledger

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Onethybeing/baton/internal/paths"
)

func tp(t *testing.T) paths.Paths {
	uh := t.TempDir()
	return paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
}

func TestAddAndRender(t *testing.T) {
	p, dir := tp(t), t.TempDir()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	must := func(_ int, err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Add(p, dir, "decision", "use sqlite, not postgres", "claude (work)", now))
	must(Add(p, dir, "todo", "add login rate limit", "you", now))
	must(Add(p, dir, "todo", "write docs", "codex (cx)", now))
	must(Add(p, dir, "gotcha", "tests need TZ=UTC", "you", now))
	must(Add(p, dir, "handoff", "Login page: build the login form", "claude (work)", now))
	if _, err := Done(p, dir, 2, "codex (cx)", now); err != nil {
		t.Fatal(err)
	}
	out := Render(p, dir)
	for _, want := range []string{"## Decisions", "use sqlite, not postgres", "## Open todos", "#3 write docs", "## Gotchas", "tests need TZ=UTC",
		"## Handoffs", "claude (work): Login page: build the login form"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "add login rate limit") {
		t.Fatalf("closed todo still listed:\n%s", out)
	}
	if _, err := Done(p, dir, 1, "you", now); err == nil {
		t.Fatal("#1 is a decision, not a todo")
	}
	if _, err := Add(p, dir, "wish", "x", "you", now); err == nil {
		t.Fatal("unknown kind accepted")
	}
}

func TestRenderIsCapped(t *testing.T) {
	p, dir := tp(t), t.TempDir()
	now := time.Now()
	for i := 0; i < 40; i++ {
		Add(p, dir, "decision", strings.Repeat("d", 900), "you", now)
		Add(p, dir, "handoff", "h", "claude (main)", now)
	}
	out := Render(p, dir)
	if n := strings.Count(out, "\n- "); n > MaxDecisions+MaxHandoffs {
		t.Fatalf("%d entries shown", n)
	}
	if strings.Contains(out, strings.Repeat("d", 400)) {
		t.Fatal("long entry not shortened")
	}
	if !strings.Contains(out, "older") {
		t.Fatal("should say that older entries are hidden")
	}
}

func TestEmpty(t *testing.T) {
	if Render(tp(t), t.TempDir()) != "" {
		t.Fatal("no entries should render nothing")
	}
}

func TestSubfoldersOfARepoShareOneContext(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	p, repo := tp(t), t.TempDir()
	exec.Command("git", "-C", repo, "init", "-q").Run()
	sub := filepath.Join(repo, "web", "src")
	os.MkdirAll(sub, 0o755)
	Add(p, sub, "decision", "shared by the whole repo", "you", time.Now())
	if !strings.Contains(Render(p, repo), "shared by the whole repo") {
		t.Fatal("subfolder note not visible from the repo root")
	}
}

func TestSimilarPathsGetTheirOwnLedger(t *testing.T) {
	p, base := tp(t), t.TempDir()
	a, b := filepath.Join(base, "api-v2"), filepath.Join(base, "api_v2")
	os.MkdirAll(a, 0o755)
	os.MkdirAll(b, 0o755)
	if File(p, a) == File(p, b) {
		t.Fatal("api-v2 and api_v2 share a ledger")
	}
}

func TestUnreadableLedgerIsNotReplaced(t *testing.T) {
	p, dir := tp(t), t.TempDir()
	os.MkdirAll(File(p, dir), 0o755) // a folder where the file should be: reading fails
	if _, err := Add(p, dir, "note", "x", "you", time.Now()); err == nil {
		t.Fatal("wrote over a ledger it could not read")
	}
}

func TestConcurrentNotesAreAllKept(t *testing.T) {
	p, dir := tp(t), t.TempDir()
	done := make(chan error)
	for i := 0; i < 20; i++ {
		go func(i int) {
			_, err := Add(p, dir, "note", fmt.Sprint("n", i), "you", time.Now())
			done <- err
		}(i)
	}
	for i := 0; i < 20; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if n := len(Load(p, dir)); n != 20 {
		t.Fatalf("kept %d of 20 notes", n)
	}
}

func TestSections(t *testing.T) {
	p, dir := tp(t), t.TempDir()
	now := time.Now()
	decision, _ := Add(p, dir, "decision", "Use Go", "you", now)
	todo, _ := Add(p, dir, "todo", "Write docs", "claude (work)", now)
	open, _ := Add(p, dir, "todo", "Add tests", "codex", now)
	Add(p, dir, "gotcha", "Windows paths", "you", now)
	if _, err := Done(p, dir, todo, "you", now); err != nil {
		t.Fatal(err)
	}
	s, err := Sections(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Decisions) != 1 || s.Decisions[0].ID != decision || s.Decisions[0].Text != "Use Go" {
		t.Fatalf("decisions %+v", s.Decisions)
	}
	if len(s.OpenTodos) != 1 || s.OpenTodos[0].ID != open || s.OpenTodos[0].By != "codex" {
		t.Fatalf("closed todo must drop out: %+v", s.OpenTodos)
	}
	if len(s.Gotchas) != 1 || s.Notes == nil || s.Handoffs == nil {
		t.Fatalf("%+v", s)
	}
}

func TestSectionsUnreadable(t *testing.T) {
	p, dir := tp(t), t.TempDir()
	if err := os.MkdirAll(File(p, dir), 0o755); err != nil { // a folder where the notes file should be
		t.Fatal(err)
	}
	if _, err := Sections(p, dir); err == nil {
		t.Fatal("unreadable notes must be an error, not empty sections")
	}
	if _, err := Sections(p, t.TempDir()); err != nil {
		t.Fatalf("no notes yet is not an error: %v", err)
	}
}

func TestItemKeepsEveryKey(t *testing.T) {
	b, _ := json.Marshal(Item{ID: 1, T: 2})
	if !strings.Contains(string(b), `"by":""`) || !strings.Contains(string(b), `"text":""`) {
		t.Fatalf("documented shape is {id, t, by, text}: %s", b)
	}
}

func TestDropHidesEntriesWithoutRenumbering(t *testing.T) {
	p, dir, now := tp(t), t.TempDir(), time.Now()
	for _, kind := range []string{"note", "decision", "gotcha", "todo", "handoff"} {
		id, err := Add(p, dir, kind, "hidden "+kind, "you", now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Drop(p, dir, id, "you", now); err != nil {
			t.Fatal(err)
		}
	}
	id, err := Add(p, dir, "todo", "keep", "you", now)
	if err != nil {
		t.Fatal(err)
	}
	if id != 11 || len(Load(p, dir)) != 11 {
		t.Fatal("ledger history changed")
	}
	if got := Render(p, dir); strings.Contains(got, "hidden") || !strings.Contains(got, "#11 keep") {
		t.Errorf("context: %s", got)
	}
	if got := OpenTodos(p, dir); len(got) != 1 || got[0].ID != 11 {
		t.Errorf("handoff todos: %v", got)
	}
	c, err := Sections(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Decisions)+len(c.Gotchas)+len(c.Notes)+len(c.Handoffs) != 0 || len(c.OpenTodos) != 1 || c.OpenTodos[0].ID != 11 {
		t.Errorf("sections: %+v", c)
	}
}
