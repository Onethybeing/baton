package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func readAll(t *testing.T, globs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, g := range globs {
		files, _ := filepath.Glob(filepath.Join("..", "..", g))
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			out[f] = string(b)
		}
	}
	return out
}

func goSources(t *testing.T) string {
	var b strings.Builder
	filepath.WalkDir(filepath.Join("..", ".."), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") && !strings.Contains(filepath.ToSlash(p), "/tests/") {
			s, _ := os.ReadFile(p)
			b.Write(s)
		}
		return nil
	})
	return b.String()
}

// ~/.baton is both the data folder and a checkout of this repo: every data path must be git-ignored,
// or someone's accounts, usage or project notes could be committed.
func TestEveryDataPathIsIgnored(t *testing.T) {
	names := regexp.MustCompile(`BatonHome, "([^"]+)"`).FindAllStringSubmatch(goSources(t), -1)
	if len(names) < 8 {
		t.Fatalf("found only %d data paths: pattern out of date?", len(names))
	}
	for _, m := range names {
		p := strings.ReplaceAll(m[1], "*", "x") // accounts.broken-*.json
		ignored := func(q string) bool {
			return exec.Command("git", "-C", filepath.Join("..", ".."), "check-ignore", "-q", "--no-index", q).Run() == nil
		}
		if !ignored(p) && !ignored(p+"/x") { // folder rules like /usage/ match what is inside
			t.Errorf("~/.baton/%s is not git-ignored", m[1])
		}
	}
}

// The docs mention only commands, settings and files that exist, and every setting is documented.
func TestDocsMatchTheCode(t *testing.T) {
	docs := readAll(t, "README.md", "docs/*.md")
	src := goSources(t)
	for _, f := range readAll(t, "install.sh", "install.ps1") { // the installers read a few settings too
		src += f
	}
	main, _ := os.ReadFile(filepath.Join("..", "..", "cmd", "baton", "main.go"))
	cmds := map[string]bool{}
	for _, m := range regexp.MustCompile(`case "([a-z-]+)"`).FindAllStringSubmatch(string(main), -1) {
		cmds[m[1]] = true
	}
	all := strings.Join(func() []string {
		var v []string
		for _, d := range docs {
			v = append(v, d)
		}
		return v
	}(), "\n")
	for f, text := range docs {
		for _, m := range regexp.MustCompile("`baton ([a-z][a-z-]*)").FindAllStringSubmatch(text, -1) {
			if !cmds[m[1]] {
				t.Errorf("%s mentions `baton %s`, which does not exist", f, m[1])
			}
		}
		for _, m := range regexp.MustCompile(`\]\(([^)#: ]+\.(md|svg|png))[)#]`).FindAllStringSubmatch(text, -1) {
			if _, err := os.Stat(filepath.Join(filepath.Dir(f), m[1])); err != nil {
				t.Errorf("%s links to %s, which does not exist", f, m[1])
			}
		}
		for _, m := range regexp.MustCompile("`(BATON_[A-Z_]+)").FindAllStringSubmatch(text, -1) {
			if !strings.Contains(src, m[1]) {
				t.Errorf("%s documents %s, which baton does not read", f, m[1])
			}
		}
	}
	for _, m := range regexp.MustCompile(`"(BATON_[A-Z_]+)"`).FindAllStringSubmatch(src, -1) {
		if !strings.Contains(all, m[1]) {
			t.Errorf("baton reads %s but no doc mentions it", m[1])
		}
	}
}
