package agents

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Onethybeing/baton/internal/fsx"
)

// Gemini CLI keeps chats in <home>/tmp/<sha256(project root)>/chats/: session-*.jsonl (a metadata
// line, one message per line, {"$set": ...} updates) or, from older versions, one session-*.json
// record. Messages have type "user" or "gemini" and content as a string or a list of {text} parts.
// (packages/core/src/services/chatRecording*.ts in google-gemini/gemini-cli.)

func geminiText(v any) string {
	if str, ok := v.(string); ok {
		return str
	}
	return textParts(v, "") // parts are {text: ...}; textParts with "" matches parts without a type
}

// parseGemini reads one chat file (both formats).
func parseGemini(f string) (ChatSummary, bool) {
	data, err := fsx.ReadFile(f)
	if err != nil {
		return ChatSummary{}, false
	}
	type msg struct{ typ, text string }
	var order []string
	msgs := map[string]msg{}
	id, title := "", ""
	addMsg := func(o map[string]any) {
		typ := s(o["type"])
		if typ != "user" && typ != "gemini" {
			return
		}
		mid := s(o["id"])
		if mid == "" {
			mid = "#" + strconv.Itoa(len(order)+1)
		}
		if _, seen := msgs[mid]; !seen {
			order = append(order, mid)
		}
		msgs[mid] = msg{typ, geminiText(o["content"])} // a later line with the same id updates it
	}
	if strings.HasSuffix(f, ".json") {
		var rec map[string]any
		if json.Unmarshal(data, &rec) != nil {
			return ChatSummary{}, false
		}
		id, title = s(rec["sessionId"]), s(rec["summary"])
		arr, _ := rec["messages"].([]any)
		for _, x := range arr {
			if o := m(x); o != nil {
				addMsg(o)
			}
		}
	} else {
		jsonLines(data, func(o map[string]any) {
			switch {
			case s(o["sessionId"]) != "":
				id = s(o["sessionId"])
				if t := s(o["summary"]); t != "" {
					title = t
				}
			case o["$set"] != nil:
				if t := s(m(o["$set"])["summary"]); t != "" {
					title = t
				}
			default:
				addMsg(o)
			}
		})
	}
	if id == "" {
		return ChatSummary{}, false
	}
	var asks []string
	reply := ""
	for _, mid := range order {
		mm := msgs[mid]
		if mm.typ == "user" && isAsk(mm.text) {
			asks = append(asks, strings.TrimSpace(mm.text))
		}
		if mm.typ == "gemini" && strings.TrimSpace(mm.text) != "" {
			reply = strings.TrimSpace(mm.text)
		}
	}
	var mt int64
	if st, err := os.Stat(f); err == nil {
		mt = st.ModTime().UnixMilli()
	}
	return ChatSummary{ID: id, Title: title, Asks: asks, Reply: reply, MTime: mt}, true
}

// geminiFiles: chat files under dir (one project, or all with tmp/*), newest first.
func geminiFiles(pattern string) []string {
	files, _ := filepath.Glob(pattern)
	type file struct {
		path  string
		mtime int64
	}
	var fs []file
	for _, f := range files {
		if !strings.HasSuffix(f, ".json") && !strings.HasSuffix(f, ".jsonl") {
			continue
		}
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			fs = append(fs, file{f, st.ModTime().UnixNano()})
		}
	}
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].mtime > fs[j].mtime })
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.path
	}
	return out
}

func projectHashes(folder string) []string {
	cands := []string{folder}
	if abs, err := filepath.Abs(folder); err == nil {
		cands = append(cands, abs, filepath.ToSlash(abs))
	}
	var out []string
	for _, c := range cands {
		sum := sha256.Sum256([]byte(c))
		out = append(out, hex.EncodeToString(sum[:]))
	}
	return out
}

// GeminiChat: the newest Gemini chat of folder (last 5 requests, reply shortened).
func GeminiChat(home, folder string) (ChatSummary, bool) {
	for _, h := range projectHashes(folder) {
		for _, f := range geminiFiles(filepath.Join(home, "tmp", h, "chats", "*")) {
			if c, ok := parseGemini(f); ok {
				sum := summary(c.ID, c.Title, c.Asks, c.Reply)
				sum.Folder, sum.MTime = folder, c.MTime
				return sum, true
			}
		}
	}
	return ChatSummary{}, false
}

// GeminiChats: up to limit Gemini chats of an account home, newest first, with all requests. The
// folder is not recorded in the files (only its hash), so Folder stays empty.
func GeminiChats(home string, limit int) []ChatSummary {
	var out []ChatSummary
	for _, f := range geminiFiles(filepath.Join(home, "tmp", "*", "chats", "*")) {
		if len(out) >= limit {
			break
		}
		if c, ok := parseGemini(f); ok {
			out = append(out, c)
		}
	}
	return out
}
