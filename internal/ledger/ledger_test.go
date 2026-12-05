package ledger

import (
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
