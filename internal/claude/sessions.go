// Package claude reads Claude Code's own data: recent chats of a folder, usage snapshots, and the
// user-level MCP servers in each account's .claude.json.
package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// Chat is one recent chat: id, modification time (ms) and title.
type Chat struct {
	ID    string `json:"id"`
	MTime int64  `json:"mtime"`
	Title string `json:"title"`
}

var reNonAlnum = regexp.MustCompile(`[^a-zA-Z0-9]`)

// ProjectDir is where Claude Code keeps a folder's chats (shared by all accounts through the links).
func ProjectDir(p paths.Paths, folder string) string {
	return filepath.Join(p.ClaudeMain, "projects", reNonAlnum.ReplaceAllString(folder, "-"))
}

func lastValue(text, typ, key string) string {
	at := strings.LastIndex(text, `{"type":"`+typ+`"`)
	if at < 0 {
		return ""
	}
	line := text[at:]
	if end := strings.IndexByte(line, '\n'); end >= 0 {
		line = line[:end]
	}
	var m map[string]any
	if json.Unmarshal([]byte(line), &m) != nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

// ChatTitle returns the display title and whether it came from the user's last prompt.
func ChatTitle(text string) (string, bool) {
	t := lastValue(text, "custom-title", "customTitle")
	if t == "" {
		t = lastValue(text, "ai-title", "aiTitle")
	}
	fromPrompt := t == ""
	if fromPrompt {
		t = lastValue(text, "last-prompt", "lastPrompt")
	}
	if t = strings.Join(strings.Fields(t), " "); t == "" {
		return "(untitled)", false
	}
	return t, fromPrompt
}

// RecentChats lists the folder's chats newest first (at most limit, only those changed after
// sinceMs), skipping chats without a message. Same rules as the old sessions.js.
func RecentChats(p paths.Paths, folder string, limit int, sinceMs int64) []Chat {
	dir := ProjectDir(p, folder)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type file struct {
		name  string
		mtime int64
	}
	var files []file
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		ms := (info.ModTime().UnixNano() + 500_000) / 1_000_000
		if ms > sinceMs {
			files = append(files, file{e.Name(), ms})
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].mtime > files[j].mtime })
	var out []Chat
	for _, f := range files {
		if len(out) >= limit {
			break
		}
		b, err := fsx.ReadFile(filepath.Join(dir, f.name))
		if err != nil {
			continue
		}
		text := string(b)
		if !strings.Contains(text, `"type":"user"`) {
			continue
		}
		title, _ := ChatTitle(text)
		out = append(out, Chat{ID: strings.TrimSuffix(f.name, ".jsonl"), MTime: f.mtime, Title: title})
	}
	return out
}

// ChatsTSV: id<tab>mtime<tab>title lines (no trailing newline), as sessions.js --tsv.
func ChatsTSV(chats []Chat) string {
	lines := make([]string, len(chats))
	for i, c := range chats {
		lines[i] = fmt.Sprintf("%s\t%d\t%s", c.ID, c.MTime, strings.ReplaceAll(c.Title, "\t", " "))
	}
	return strings.Join(lines, "\n")
}
