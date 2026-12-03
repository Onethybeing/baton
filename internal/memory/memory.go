// Package memory keeps a project's agent instruction files in step (`baton memory`): CLAUDE.md,
// AGENTS.md (Codex and others), GEMINI.md and .github/copilot-instructions.md. Nothing is written
// without --write, and the dry run shows what would change.
package memory

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Files are the instruction files each agent reads, in display order.
var Files = []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md", filepath.Join(".github", "copilot-instructions.md")}

// File is one instruction file's state.
type File struct {
	Name   string
	Exists bool
	Size   int64
	Newest bool
	Same   bool // same content as the newest file
}

// Status reports the instruction files in dir.
func Status(dir string) []File {
	out := make([]File, len(Files))
	newest, newestT := -1, int64(0)
	for i, n := range Files {
		out[i].Name = n
		if st, err := os.Stat(filepath.Join(dir, n)); err == nil {
			out[i].Exists, out[i].Size = true, st.Size()
			if t := st.ModTime().UnixNano(); newest < 0 || t > newestT {
				newest, newestT = i, t
			}
		}
	}
	if newest >= 0 {
		out[newest].Newest = true
		src, _ := os.ReadFile(filepath.Join(dir, Files[newest]))
		for i := range out {
			if b, err := os.ReadFile(filepath.Join(dir, Files[i])); err == nil {
				out[i].Same = bytes.Equal(norm(b), norm(src))
			}
		}
	}
	return out
}

func norm(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }

func lineCount(b []byte) int {
	s := strings.TrimRight(string(norm(b)), "\n")
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// Sync copies the source file (from, or the newest one) to the other instruction files. With
// write=false it only returns what it would do.
func Sync(dir, from string, write bool) ([]string, error) {
	src := ""
	if from != "" {
		for _, n := range Files {
			if filepath.ToSlash(n) == filepath.ToSlash(from) {
				src = n
			}
		}
		if src == "" {
			return nil, fmt.Errorf("--from must be one of: %s", strings.Join(Files, ", "))
		}
	} else {
		for _, f := range Status(dir) {
			if f.Newest {
				src = f.Name
			}
		}
	}
	if src == "" {
		return nil, fmt.Errorf("no instruction file here (%s)", strings.Join(Files, ", "))
	}
	data, err := os.ReadFile(filepath.Join(dir, src))
	if err != nil {
		return nil, err
	}
	plan := []string{fmt.Sprintf("source: %s (%d lines)", src, lineCount(data))}
	changes := 0
	for _, n := range Files {
		if n == src {
			continue
		}
		target := filepath.Join(dir, n)
		old, err := os.ReadFile(target)
		switch {
		case err == nil && bytes.Equal(norm(old), norm(data)):
			continue
		case err == nil:
			plan = append(plan, fmt.Sprintf("%s: update (%d lines -> %d)", n, lineCount(old), lineCount(data)))
		default:
			plan = append(plan, fmt.Sprintf("%s: create", n))
		}
		changes++
		if write {
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return plan, err
			}
			if err := os.WriteFile(target, data, 0o644); err != nil {
				return plan, err
			}
		}
	}
	if changes == 0 {
		plan = append(plan, "all instruction files are already in step")
	} else if !write {
		plan = append(plan, "dry run: nothing changed; add --write to apply")
	}
	return plan, nil
}
