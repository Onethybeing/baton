// Package repo checks the repository itself (issue #18): every tracked top-level file, package and
// test folder must be described in CONTEXT.md, README.md or CONTRIBUTING.md, so nothing redundant or
// undocumented piles up.
package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// kept without a mention: repository plumbing every project has
var plumbing = map[string]bool{"README.md": true, "CONTEXT.md": true, "CONTRIBUTING.md": true, ".gitattributes": true, ".gitignore": true, "go.mod": true, "go.sum": true, "LICENSE": true}

// documented: text names key as a whole path (internal/path must not match internal/paths); the
// path may continue with "/" (a file inside the folder).
func documented(key, text string) bool {
	re := regexp.MustCompile(`(^|[^A-Za-z0-9_.-])` + regexp.QuoteMeta(key) + `([^A-Za-z0-9_-]|$)`)
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		end := m[1]
		if end > 0 && text[end-1] == '.' { // "install" followed by ".sh" is another file
			continue
		}
		return true
	}
	return false
}

func TestEveryTrackedPathIsDocumented(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	out, err := exec.Command("git", "-C", root, "ls-files").Output()
	if err != nil {
		t.Skip("not a git checkout")
	}
	var docs strings.Builder
	for _, f := range []string{"CONTEXT.md", "README.md", "CONTRIBUTING.md"} {
		b, _ := os.ReadFile(filepath.Join(root, f))
		docs.Write(b)
	}
	text := docs.String()
	seen := map[string]bool{}
	var missing []string
	for _, f := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.Split(f, "/")
		key := parts[0] // a root file, or a folder: internal/<pkg>, tests/<dir>, others by first part
		if len(parts) > 2 && (parts[0] == "internal" || parts[0] == "tests" || parts[0] == "cmd") {
			key = parts[0] + "/" + parts[1]
		}
		if seen[key] || plumbing[key] {
			continue
		}
		seen[key] = true
		if !documented(key, text) {
			missing = append(missing, key)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("not described in CONTEXT.md / README.md / CONTRIBUTING.md (document or delete): %s", strings.Join(missing, ", "))
	}
}

func TestDocumentedMatchesWholePaths(t *testing.T) {
	text := "| `internal/paths` | x |\n| `install.sh` | y |\n see internal/accounts/store.go"
	for key, want := range map[string]bool{"internal/paths": true, "internal/path": false, "install.sh": true, "install": false, "internal/accounts": true, "internal/account": false} {
		if got := documented(key, text); got != want {
			t.Errorf("documented(%q) = %v, want %v", key, got, want)
		}
	}
}
