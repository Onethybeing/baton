package agents

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/klauspost/compress/zstd"

	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// ChatSummary: what a handoff note (or a search) needs from a chat.
type ChatSummary struct {
	ID, Title string
	Asks      []string
	Reply     string
	Folder    string // the folder the chat ran in
	MTime     int64  // last change, ms

	TitleFromPrompt bool   `json:"-"` // Claude can use the last prompt as a display title.
	Path            string `json:"-"` // file path on disk (empty for OpenCode)
}

func summary(id, title string, asks []string, reply string) ChatSummary {
	if len(asks) > 5 {
		asks = asks[len(asks)-5:]
	}
	if r := []rune(reply); len(r) > 1500 {
		reply = string(r[:1500])
	}
	return ChatSummary{ID: id, Title: title, Asks: asks, Reply: reply}
}

func isAsk(t string) bool {
	return strings.TrimSpace(t) != "" && !strings.HasPrefix(strings.TrimLeft(t, " \t\r\n"), "<")
}

func samePath(a, b string) bool {
	n := func(x string) string {
		if abs, err := filepath.Abs(x); err == nil {
			x = abs
		}
		if real, err := filepath.EvalSymlinks(x); err == nil { // tools log the resolved folder (macOS: /private/var)
			x = real
		}
		return strings.TrimRight(x, `\/`)
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(n(a), n(b))
	}
	return n(a) == n(b)
}

func jsonLines(data []byte, fn func(map[string]any)) {
	for _, line := range bytes.Split(data, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var o map[string]any
		if json.Unmarshal(line, &o) == nil {
			fn(o)
		}
	}
}

func m(v any) map[string]any { x, _ := v.(map[string]any); return x }
func s(v any) string         { x, _ := v.(string); return x }

// textParts joins the "text" of parts whose type is typ.
func textParts(v any, typ string) string {
	arr, _ := v.([]any)
	var out []string
	for _, p := range arr {
		if pm := m(p); pm != nil && s(pm["type"]) == typ {
			out = append(out, s(pm["text"]))
		}
	}
	return strings.Join(out, "\n")
}

var reNonAlnum = regexp.MustCompile(`[^a-zA-Z0-9]`)

// ClaudeChat: title, recent requests and last reply of a Claude chat, from its transcript.
func ClaudeChat(p paths.Paths, folder, id string) (ChatSummary, bool) {
	if id == "" {
		return ChatSummary{}, false
	}
	data, err := fsx.ReadFile(filepath.Join(p.ClaudeMain, "projects", reNonAlnum.ReplaceAllString(folder, "-"), id+".jsonl"))
	if err != nil {
		return ChatSummary{}, false
	}
	var asks []string
	reply, title := "", ""
	jsonLines(data, func(o map[string]any) {
		typ := s(o["type"])
		if typ == "ai-title" || typ == "custom-title" {
			if t := s(o["aiTitle"]); t != "" {
				title = t
			} else if t := s(o["customTitle"]); t != "" {
				title = t
			}
		}
		var text string
		if msg := m(o["message"]); msg != nil {
			if str, ok := msg["content"].(string); ok {
				text = str
			} else {
				text = textParts(msg["content"], "text")
			}
		}
		if strings.TrimSpace(text) == "" {
			return
		}
		if meta, _ := o["isMeta"].(bool); typ == "user" && !meta && !strings.HasPrefix(strings.TrimLeft(text, " \t\r\n"), "<") {
			asks = append(asks, strings.TrimSpace(text))
		}
		if typ == "assistant" {
			reply = strings.TrimSpace(text)
		}
	})
	return summary(id, title, asks, reply), true
}

var zdec, _ = zstd.NewReader(nil)

// readLog reads a Codex log; .zst files are decompressed.
func readLog(f string) ([]byte, error) {
	data, err := fsx.ReadFile(f)
	if err != nil || !strings.HasSuffix(f, ".zst") {
		return data, err
	}
	return zdec.DecodeAll(data, nil)
}

var reRollout = regexp.MustCompile(`^rollout-.*\.jsonl(\.zst)?$`)

// codexFiles: <home>/sessions/YYYY/MM/DD/rollout-<time>-<id>.jsonl[.zst], newest first.
func codexFiles(home string) []string {
	var files []string
	filepath.WalkDir(filepath.Join(home, "sessions"), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && reRollout.MatchString(d.Name()) {
			files = append(files, path)
		}
		return nil
	})
	sort.SliceStable(files, func(i, j int) bool { return filepath.Base(files[i]) > filepath.Base(files[j]) }) // names start with the time
	return files
}

// parseCodex reads one Codex chat with all its requests (title from session_index.jsonl).
func parseCodex(home, f string, titles map[string]string) (ChatSummary, bool) {
	data, err := readLog(f)
	if err != nil {
		return ChatSummary{}, false
	}
	var items, events []string
	cwd, id, reply := "", "", ""
	jsonLines(data, func(o map[string]any) {
		pl := m(o["payload"])
		switch typ := s(o["type"]); {
		case typ == "session_meta":
			if c := s(pl["cwd"]); c != "" {
				cwd = c
			}
			if x := s(pl["id"]); x != "" {
				id = x
			} else if x := s(pl["session_id"]); x != "" {
				id = x
			}
		case typ == "event_msg" && s(pl["type"]) == "item_completed" && s(m(pl["item"])["type"]) == "UserMessage":
			if t := textParts(m(pl["item"])["content"], "text"); isAsk(t) {
				items = append(items, strings.TrimSpace(t))
			}
		case typ == "event_msg" && s(pl["type"]) == "user_message":
			if t, ok := pl["message"].(string); ok && isAsk(t) { // older Codex versions
				events = append(events, strings.TrimSpace(t))
			}
		case typ == "response_item" && s(pl["type"]) == "message" && s(pl["role"]) == "assistant":
			if t := textParts(pl["content"], "output_text"); strings.TrimSpace(t) != "" {
				reply = strings.TrimSpace(t)
			}
		}
	})
	if cwd == "" {
		return ChatSummary{}, false
	}
	if len(items) == 0 {
		items = events
	}
	var mt int64
	if st, err := os.Stat(f); err == nil {
		mt = st.ModTime().UnixMilli()
	}
	return ChatSummary{ID: id, Title: titles[id], Asks: items, Reply: reply, Folder: cwd, MTime: mt, Path: f}, true
}

func codexTitles(home string) map[string]string {
	titles := map[string]string{}
	if idx, err := fsx.ReadFile(filepath.Join(home, "session_index.jsonl")); err == nil {
		jsonLines(idx, func(o map[string]any) {
			if s(o["thread_name"]) != "" {
				titles[s(o["id"])] = s(o["thread_name"]) // last rename wins
			}
		})
	}
	return titles
}

// CodexChats: up to limit Codex chats of an account home (all if limit <= 0), newest first, with all requests.
func CodexChats(home string, limit int) []ChatSummary {
	titles := codexTitles(home)
	var out []ChatSummary
	for _, f := range codexFiles(home) {
		if limit > 0 && len(out) >= limit {
			break
		}
		if c, ok := parseCodex(home, f, titles); ok {
			out = append(out, c)
		}
	}
	return out
}

// CodexChat: the newest Codex chat started in folder (last 5 requests, reply shortened).
func CodexChat(home, folder string) (ChatSummary, bool) {
	files := codexFiles(home)
	if len(files) > 50 {
		files = files[:50]
	}
	titles := codexTitles(home)
	for _, f := range files {
		if c, ok := parseCodex(home, f, titles); ok && samePath(c.Folder, folder) {
			sum := summary(c.ID, c.Title, c.Asks, c.Reply)
			sum.Folder, sum.MTime = c.Folder, c.MTime
			return sum, true
		}
	}
	return ChatSummary{}, false
}

var (
	reYamlTitle = regexp.MustCompile(`(?m)^(?:name|title|summary):[ \t]*(.+)$`)
	reEndQuote  = regexp.MustCompile(`^['"]|['"]$`) // one quote at each end, as agents.js
)

// copilotFiles: <home>/session-state/<id>/events.jsonl, newest first.
func copilotFiles(home string) []string {
	root := filepath.Join(home, "session-state")
	entries, _ := os.ReadDir(root)
	type file struct {
		path  string
		mtime int64
	}
	var files []file
	for _, e := range entries {
		f := filepath.Join(root, e.Name(), "events.jsonl")
		if st, err := os.Stat(f); err == nil {
			files = append(files, file{f, st.ModTime().UnixNano()})
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].mtime > files[j].mtime })
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.path
	}
	return out
}

// parseCopilot reads one Copilot chat with all its requests (title from workspace.yaml).
func parseCopilot(f string) (ChatSummary, bool) {
	data, err := fsx.ReadFile(f)
	if err != nil {
		return ChatSummary{}, false
	}
	cwd, reply := "", ""
	var asks []string
	jsonLines(data, func(o map[string]any) {
		d := m(o["data"])
		switch typ := s(o["type"]); typ {
		case "session.start", "session.resume":
			if c := s(m(d["context"])["cwd"]); c != "" {
				cwd = c
			}
		case "user.message":
			if t, ok := d["content"].(string); ok && isAsk(t) {
				asks = append(asks, strings.TrimSpace(t))
			}
		case "assistant.message":
			if t, ok := d["content"].(string); ok && strings.TrimSpace(t) != "" {
				reply = strings.TrimSpace(t)
			}
		}
	})
	if cwd == "" {
		return ChatSummary{}, false
	}
	title := copilotTitle(f)
	var mt int64
	if st, err := os.Stat(f); err == nil {
		mt = st.ModTime().UnixMilli()
	}
	return ChatSummary{ID: filepath.Base(filepath.Dir(f)), Title: title, Asks: asks, Reply: reply, Folder: cwd, MTime: mt, Path: f}, true
}

func copilotTitle(eventsFile string) string {
	if y, err := fsx.ReadFile(filepath.Join(filepath.Dir(eventsFile), "workspace.yaml")); err == nil {
		if mm := reYamlTitle.FindSubmatch(y); mm != nil {
			return reEndQuote.ReplaceAllString(strings.TrimSpace(string(mm[1])), "")
		}
	}
	return ""
}

// CopilotChats: up to limit Copilot chats of an account home (all if limit <= 0), newest first, with all requests.
func CopilotChats(home string, limit int) []ChatSummary {
	var out []ChatSummary
	for _, f := range copilotFiles(home) {
		if limit > 0 && len(out) >= limit {
			break
		}
		if c, ok := parseCopilot(f); ok {
			out = append(out, c)
		}
	}
	return out
}

// CopilotChat: the newest Copilot chat started in folder (last 5 requests, reply shortened).
func CopilotChat(home, folder string) (ChatSummary, bool) {
	files := copilotFiles(home)
	if len(files) > 50 {
		files = files[:50]
	}
	for _, f := range files {
		if c, ok := parseCopilot(f); ok && samePath(c.Folder, folder) {
			sum := summary(c.ID, c.Title, c.Asks, c.Reply)
			sum.Folder, sum.MTime = c.Folder, c.MTime
			return sum, true
		}
	}
	return ChatSummary{}, false
}

// LastChat: the newest chat of codex/copilot in folder (used to resume fan-out workers).
func LastChat(agent, home, folder string) (ChatSummary, bool) {
	switch agent {
	case "codex":
		return CodexChat(home, folder)
	case "copilot":
		return CopilotChat(home, folder)
	case "gemini":
		return GeminiChat(home, folder)
	case "opencode":
		return OpenCodeChat(home, folder)
	}
	return ChatSummary{}, false
}
