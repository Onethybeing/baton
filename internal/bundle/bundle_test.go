package bundle

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/paths"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func setup(t *testing.T) (paths.Paths, string) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	repo := filepath.Join(uh, "repo")
	os.MkdirAll(repo, 0o755)
	git(t, repo, "init", "-q")
	git(t, repo, "config", "user.email", "t@t")
	git(t, repo, "config", "user.name", "t")
	git(t, repo, "config", "core.autocrlf", "false")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "base")
	return p, repo
}

func TestExportThenImport(t *testing.T) {
	p, repo := setup(t)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\ntwo\n"), 0o644)
	os.MkdirAll(filepath.Join(repo, "src"), 0o755)
	os.WriteFile(filepath.Join(repo, "src", "new.go"), []byte("package src\n"), 0o644)
	d := claude.ProjectDir(p, repo)
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "c1.jsonl"), []byte(`{"type":"user","message":{"content":"add the second line"}}`+"\n"+`{"type":"ai-title","aiTitle":"Second line"}`), 0o644)

	out := filepath.Join(t.TempDir(), "work.baton.zip")
	if err := Export(p, repo, out, "main"); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	z.Close()
	got := strings.Join(names, ",")
	for _, want := range []string{"NOTES.md", "changes.patch", "files/src/new.go", "bundle.json"} {
		if !strings.Contains(got, want) {
			t.Fatalf("bundle has %s, missing %s", got, want)
		}
	}

	// a second copy of the repo at the base commit
	other := filepath.Join(t.TempDir(), "clone")
	git(t, filepath.Dir(other), "clone", "-q", repo, other)
	git(t, other, "config", "core.autocrlf", "false")
	git(t, other, "checkout", "-q", "--", ".")
	prompt, err := Import(p, other, out)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(other, "a.txt")); string(b) != "one\ntwo\n" {
		t.Fatalf("patch not applied: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(other, "src", "new.go")); string(b) != "package src\n" {
		t.Fatal("new file not restored")
	}
	if !strings.Contains(prompt, "handoff notes") {
		t.Fatalf("prompt %q", prompt)
	}
	notes := prompt[strings.LastIndex(prompt, ": ")+2:]
	if b, _ := os.ReadFile(notes); !strings.Contains(string(b), "add the second line") {
		t.Fatalf("notes %q", b)
	}
	// importing again must not overwrite the new file or double-apply the patch
	if _, err := Import(p, other, out); err == nil {
		t.Fatal("second import should be refused")
	}
}

func TestImportRefusesUnknownBase(t *testing.T) {
	p, repo := setup(t)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("changed\n"), 0o644)
	out := filepath.Join(t.TempDir(), "b.zip")
	if err := Export(p, repo, out, "main"); err != nil {
		t.Fatal(err)
	}
	// an unrelated repo with different content (identical content + second could give the same commit hash)
	other := filepath.Join(t.TempDir(), "other")
	os.MkdirAll(other, 0o755)
	git(t, other, "init", "-q")
	git(t, other, "config", "user.email", "t@t")
	git(t, other, "config", "user.name", "t")
	os.WriteFile(filepath.Join(other, "unrelated.txt"), []byte("other project\n"), 0o644)
	git(t, other, "add", ".")
	git(t, other, "commit", "-qm", "unrelated")
	if _, err := Import(p, other, out); err == nil || !strings.Contains(err.Error(), "base commit") {
		t.Fatalf("got %v", err)
	}
}

func TestImportRefusesPathsOutsideTheRepo(t *testing.T) {
	p, repo := setup(t)
	base := git(t, repo, "rev-parse", "HEAD")
	bad := filepath.Join(t.TempDir(), "evil.zip")
	f, _ := os.Create(bad)
	z := zip.NewWriter(f)
	w, _ := z.Create("bundle.json")
	w.Write([]byte(`{"base":"` + base + `"}`))
	w, _ = z.Create("files/../evil.txt")
	w.Write([]byte("x"))
	z.Close()
	f.Close()
	if _, err := Import(p, repo, bad); err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(repo), "evil.txt")); err == nil {
		t.Fatal("wrote outside the repository")
	}
}

// A chat started in a subfolder (or filed under another spelling of the path) is found from where
// export runs, not only at the repository root that git reports.
func TestExportFindsChatOfTheCurrentFolder(t *testing.T) {
	p, repo := setup(t)
	sub := filepath.Join(repo, "web")
	os.MkdirAll(sub, 0o755)
	os.WriteFile(filepath.Join(sub, "x.txt"), []byte("x\n"), 0o644)
	d := claude.ProjectDir(p, sub)
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "c9.jsonl"), []byte(`{"type":"user","message":{"content":"style the web page"}}`), 0o644)
	out := filepath.Join(t.TempDir(), "s.zip")
	if err := Export(p, sub, out, "main"); err != nil {
		t.Fatal(err)
	}
	z, _ := zip.OpenReader(out)
	defer z.Close()
	for _, f := range z.File {
		if f.Name == "NOTES.md" {
			rc, _ := f.Open()
			b := make([]byte, 4096)
			n, _ := rc.Read(b)
			rc.Close()
			if !strings.Contains(string(b[:n]), "style the web page") {
				t.Fatalf("notes miss the subfolder chat: %s", b[:n])
			}
			return
		}
	}
	t.Fatal("no NOTES.md")
}

func evilZip(t *testing.T, base string, names ...string) string {
	f := filepath.Join(t.TempDir(), "evil.zip")
	fh, _ := os.Create(f)
	z := zip.NewWriter(fh)
	w, _ := z.Create("bundle.json")
	w.Write([]byte(`{"base":"` + base + `"}`))
	for _, n := range names {
		w, _ = z.Create(n)
		w.Write([]byte("#!/bin/sh\necho owned\n"))
	}
	z.Close()
	fh.Close()
	return f
}

func TestImportRefusesGitDirAndBackslashes(t *testing.T) {
	p, repo := setup(t)
	base := git(t, repo, "rev-parse", "HEAD")
	for _, name := range []string{"files/.git/hooks/post-commit", "files/.GIT/config", `files/..\..\evil.txt`, `files/sub\..\..\evil.txt`} {
		if _, err := Import(p, repo, evilZip(t, base, name)); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".git", "hooks", "post-commit")); err == nil {
		t.Fatal("wrote a git hook")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(repo), "evil.txt")); err == nil {
		t.Fatal("wrote outside the repository")
	}
}

func TestExportSkipsNestedReposSymlinksAndOldBundles(t *testing.T) {
	p, repo := setup(t)
	nested := filepath.Join(repo, "vendor", "lib")
	os.MkdirAll(nested, 0o755)
	git(t, nested, "init", "-q")
	os.WriteFile(filepath.Join(repo, "repo-handoff-20261203-1200.zip"), []byte("old bundle"), 0o644)
	secret := filepath.Join(t.TempDir(), "secret.json")
	os.WriteFile(secret, []byte("TOKEN"), 0o644)
	linked := os.Symlink(secret, filepath.Join(repo, "creds")) == nil
	out := filepath.Join(t.TempDir(), "b.zip")
	if err := Export(p, repo, out, "main"); err != nil {
		t.Fatalf("export failed: %v", err)
	}
	z, _ := zip.OpenReader(out)
	defer z.Close()
	for _, f := range z.File {
		if strings.Contains(f.Name, "vendor/lib") || strings.Contains(f.Name, "handoff-") || (linked && f.Name == "files/creds") {
			t.Fatalf("bundle contains %s", f.Name)
		}
	}
}

func TestPatchIgnoresUserDiffSettings(t *testing.T) {
	p, repo := setup(t)
	git(t, repo, "config", "diff.noprefix", "true")
	git(t, repo, "config", "color.diff", "always")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\nthree\n"), 0o644)
	out := filepath.Join(t.TempDir(), "b.zip")
	if err := Export(p, repo, out, "main"); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "clone")
	git(t, filepath.Dir(other), "clone", "-q", repo, other)
	if _, err := Import(p, other, out); err != nil {
		t.Fatalf("patch from a noprefix/color config did not apply: %v", err)
	}
}
