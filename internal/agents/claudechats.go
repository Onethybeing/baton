package agents

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// ClaudeChats: up to limit Claude chats in every folder (all if limit <= 0; shared by all accounts),
// newest first, with all requests and the folder they ran in (the "cwd" Claude Code records).
func ClaudeChats(p paths.Paths, limit int) []ChatSummary {
	type file struct {
		path  string
		mtime int64
	}
	var files []file
	dirs, _ := os.ReadDir(filepath.Join(p.ClaudeMain, "projects"))
	for _, d := range dirs {
		dir := filepath.Join(p.ClaudeMain, "projects", d.Name())
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") {
				if info, err := e.Info(); err == nil {
					files = append(files, file{filepath.Join(dir, e.Name()), info.ModTime().UnixMilli()})
				}
			}
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].mtime > files[j].mtime })
	var out []ChatSummary
	for _, f := range files {
		if limit > 0 && len(out) >= limit {
			break
		}
		data, err := fsx.ReadFile(f.path)
		if err != nil {
			continue
		}
		var asks []string
		cwd := ""
		jsonLines(data, func(o map[string]any) {
			if c := s(o["cwd"]); c != "" && cwd == "" {
				cwd = c
			}
			if s(o["type"]) != "user" {
				return
			}
			if meta, _ := o["isMeta"].(bool); meta {
				return
			}
			var text string
			if msg := m(o["message"]); msg != nil {
				if str, ok := msg["content"].(string); ok {
					text = str
				} else {
					text = textParts(msg["content"], "text")
				}
			}
			if isAsk(text) {
				asks = append(asks, strings.TrimSpace(text))
			}
		})
		if len(asks) == 0 {
			continue // no message: nothing to find
		}
		title, fromPrompt := claude.ChatTitle(string(data))
		out = append(out, ChatSummary{ID: strings.TrimSuffix(filepath.Base(f.path), ".jsonl"), Title: title,
			TitleFromPrompt: fromPrompt, Asks: asks, Folder: cwd, MTime: f.mtime, Path: f.path})
	}
	return out
}
