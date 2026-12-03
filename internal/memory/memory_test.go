package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func repo(t *testing.T) string {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "AGENTS.md"), []byte("old rules\n"), 0o644)
	os.WriteFile(filepath.Join(d, "CLAUDE.md"), []byte("new rules\nline 2\n"), 0o644)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(d, "AGENTS.md"), old, old)
	return d
}

func TestStatus(t *testing.T) {
	d := repo(t)
	st := Status(d)
	if len(st) != 4 || !st[0].Exists || st[0].Name != "CLAUDE.md" || !st[0].Newest || st[2].Exists {
		t.Fatalf("status %+v", st)
	}
}

func TestSyncDryRunWritesNothing(t *testing.T) {
	d := repo(t)
	plan, err := Sync(d, "", false)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(plan, "\n")
	if !strings.Contains(joined, "source: CLAUDE.md") || !strings.Contains(joined, "AGENTS.md: update") || !strings.Contains(joined, "GEMINI.md: create") {
		t.Fatalf("plan %q", plan)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "AGENTS.md")); string(b) != "old rules\n" {
		t.Fatal("dry run changed a file")
	}
	if _, err := os.Stat(filepath.Join(d, "GEMINI.md")); err == nil {
		t.Fatal("dry run created a file")
	}
}

func TestSyncWrite(t *testing.T) {
	d := repo(t)
	if _, err := Sync(d, "", true); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"AGENTS.md", "GEMINI.md", filepath.Join(".github", "copilot-instructions.md")} {
		if b, _ := os.ReadFile(filepath.Join(d, f)); string(b) != "new rules\nline 2\n" {
			t.Fatalf("%s = %q", f, b)
		}
	}
	if plan, _ := Sync(d, "", false); !strings.Contains(strings.Join(plan, "\n"), "already in step") {
		t.Fatalf("second sync: %q", plan)
	}
}

func TestSyncFromChosenSource(t *testing.T) {
	d := repo(t)
	Sync(d, "AGENTS.md", true)
	if b, _ := os.ReadFile(filepath.Join(d, "CLAUDE.md")); string(b) != "old rules\n" {
		t.Fatalf("CLAUDE.md = %q", b)
	}
	if _, err := Sync(d, "README.md", true); err == nil {
		t.Fatal("unknown source accepted")
	}
}

func TestSyncNothingToCopy(t *testing.T) {
	if _, err := Sync(t.TempDir(), "", false); err == nil {
		t.Fatal("expected an error when no memory file exists")
	}
}
