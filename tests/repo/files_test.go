// Package repo checks the repository itself (issue #18): every tracked top-level file, package and
// test folder must be described in CONTEXT.md, README.md or CONTRIBUTING.md, so nothing redundant or
// undocumented piles up.
package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// kept without a mention: repository plumbing every project has
var plumbing = map[string]bool{"README.md": true, "CONTEXT.md": true, "CONTRIBUTING.md": true, ".gitattributes": true, ".gitignore": true, "go.mod": true, "go.sum": true, "LICENSE": true}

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
		if !strings.Contains(text, key) {
			missing = append(missing, key)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("not described in CONTEXT.md / README.md / CONTRIBUTING.md (document or delete): %s", strings.Join(missing, ", "))
	}
}
