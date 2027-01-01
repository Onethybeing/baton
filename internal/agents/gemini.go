package agents

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/Onethybeing/baton/internal/fsx"
)

// Gemini CLI keeps chats in <home>/tmp/<project>/chats/, where <project> is the short id that
// <home>/projects.json maps the project root to (newer releases), or sha256(project root) (older
// ones). Files are session-*.jsonl (a metadata line, one message per line, and update records:
// {"$set": ...}, {"$rewindTo": id}, {"$patch": ...}) or, from older versions, one session-*.json.
// Messages have type "user" or "gemini" (also info/error/warning) and content as a string or a list
// of {text} parts. Source: packages/core/src/services/chatRecording*.ts and config/storage.ts,
// projectRegistry.ts in google-gemini/gemini-cli.

func geminiText(v any) string {
	if str, ok := v.(string); ok {
		return str
	}
	arr, _ := v.([]any)
	var out []string
	for _, p := range arr {
		pm := m(p)
		if pm == nil {
			continue
		}
		if thought, _ := pm["thought"].(bool); thought {
			continue
		}
		if typ := s(pm["type"]); typ != "" && typ != "text" {
			continue
		}
		if t := s(pm["text"]); t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, "\n")
}

// geminiLog replays the records of one chat like Gemini's own loader.
type geminiLog struct {
	order []string
	msgs  map[string]map[string]any
}

func (g *geminiLog) put(o map[string]any) {
	id := s(o["id"])
	if id == "" {
		id = "#" + strconv.Itoa(len(g.order)+1)
	}
	if _, seen := g.msgs[id]; !seen {
		g.order = append(g.order, id)
	}
	g.msgs[id] = o // a later record with the same id replaces it
}

func (g *geminiLog) remove(id string) {
	if _, ok := g.msgs[id]; !ok {
		return
	}
	delete(g.msgs, id)
	for i, x := range g.order {
		if x == id {
			g.order = append(g.order[:i], g.order[i+1:]...)
			break
		}
	}
}

// rewind removes the message with id and everything after it (everything, if id is unknown).
func (g *geminiLog) rewind(id string) {
	for i, x := range g.order {
		if x == id {
			for _, y := range g.order[i:] {
				delete(g.msgs, y)
			}
			g.order = g.order[:i]
			return
		}
	}
	g.order, g.msgs = nil, map[string]map[string]any{}
}

func (g *geminiLog) patch(p map[string]any) {
	if old, ok := g.msgs[s(p["id"])]; ok {
		for k, v := range p {
			old[k] = v
		}
	}
}

// replayGemini loads and replays one Gemini chat file (both .json and .jsonl formats).
func replayGemini(f string) (id, title string, g *geminiLog, ok bool) {
	data, err := fsx.ReadFile(f)
	if err != nil {
		return "", "", nil, false
	}
	g = &geminiLog{msgs: map[string]map[string]any{}}
	if strings.HasSuffix(f, ".json") {
		var rec map[string]any
		if json.Unmarshal(data, &rec) != nil {
			return "", "", nil, false
		}
		id, title = s(rec["sessionId"]), s(rec["summary"])
		arr, _ := rec["messages"].([]any)
		for _, x := range arr {
			if o := m(x); o != nil {
				g.put(o)
			}
		}
	} else {
		jsonLines(data, func(o map[string]any) {
			switch {
			case s(o["$rewindTo"]) != "":
				g.rewind(s(o["$rewindTo"]))
			case m(o["$patch"]) != nil:
				pt := m(o["$patch"])
				if s(pt["id"]) != "" {
					g.patch(pt)
				}
				if ups, ok := pt["updates"].([]any); ok {
					for _, u := range ups {
						if um := m(u); um != nil && s(um["id"]) != "" {
							g.patch(um)
						}
					}
				}
				if rm, ok := pt["removeIds"].([]any); ok {
					for _, r := range rm {
						g.remove(s(r))
					}
				}
			case m(o["$set"]) != nil:
				set := m(o["$set"])
				if t := s(set["summary"]); t != "" {
					title = t
				}
				if arr, ok := set["messages"].([]any); ok {
					g.order, g.msgs = nil, map[string]map[string]any{}
					for _, x := range arr {
						if mm := m(x); mm != nil {
							g.put(mm)
						}
					}
				}
			case s(o["sessionId"]) != "" && s(o["projectHash"]) != "":
				id = s(o["sessionId"])
				if t := s(o["summary"]); t != "" {
					title = t
				}
			case s(o["id"]) != "":
				g.put(o)
			}
		})
	}
	if id == "" {
		return "", "", nil, false
	}
	return id, title, g, true
}

// parseGemini reads one chat file (both formats).
func parseGemini(f string) (ChatSummary, bool) {
	id, title, g, ok := replayGemini(f)
	if !ok {
		return ChatSummary{}, false
	}
	var asks []string
	reply := ""
	for _, mid := range g.order {
		o := g.msgs[mid]
		text := geminiText(o["content"])
		switch s(o["type"]) {
		case "user":
			if isAsk(text) {
				asks = append(asks, strings.TrimSpace(text))
			}
		case "gemini":
			if strings.TrimSpace(text) != "" {
				reply = strings.TrimSpace(text)
			}
		}
	}
	var mt int64
	if st, err := os.Stat(f); err == nil {
		mt = st.ModTime().UnixMilli()
	}
	return ChatSummary{ID: id, Title: title, Asks: asks, Reply: reply, MTime: mt, Path: f}, true
}

// Use directory entries so brackets in home paths stay literal.
func geminiAllChatFiles(home string) []string {
	root := filepath.Join(home, "tmp")
	entries, _ := os.ReadDir(root)
	var dirs []string
	for _, e := range entries {
		path := filepath.Join(root, e.Name())
		if st, err := os.Stat(path); err == nil && st.IsDir() {
			dirs = append(dirs, filepath.Join(path, "chats"))
		}
	}
	return geminiChatFiles(dirs...)
}

func geminiChatFiles(dirs ...string) []string {
	type file struct {
		path  string
		mtime int64
	}
	var fs []file
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".json") && !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
				fs = append(fs, file{path, st.ModTime().UnixNano()})
			}
		}
	}
	// ReadDir is sorted by name. Keep that order for equal timestamps.
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].mtime > fs[j].mtime })
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.path
	}
	return out
}

func geminiFolders(home string) map[string]string {
	reg := geminiRegistry(home)
	paths := make([]string, 0, len(reg))
	for p := range reg {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	folders := make(map[string]string, len(reg))
	for _, p := range paths {
		folders[reg[p]] = p
	}
	return folders
}

// geminiKey is how projects.json stores a project root (resolved; lowercase on Windows).
func geminiKey(folder string) string {
	if abs, err := filepath.Abs(folder); err == nil {
		folder = abs
	}
	if runtime.GOOS == "windows" {
		folder = strings.ToLower(folder)
	}
	return folder
}

func geminiRegistry(home string) map[string]string {
	var reg struct {
		Projects map[string]string `json:"projects"`
	}
	if b, err := fsx.ReadFile(filepath.Join(home, "projects.json")); err == nil {
		json.Unmarshal(b, &reg)
	}
	return reg.Projects
}

// projectDirs: where folder's chats may be: the registry's short id first, then the hash forms.
func projectDirs(home, folder string) []string {
	var ids []string
	if slug := geminiRegistry(home)[geminiKey(folder)]; slug != "" {
		ids = append(ids, slug)
	}
	cands := []string{folder}
	if abs, err := filepath.Abs(folder); err == nil {
		cands = append(cands, abs, filepath.ToSlash(abs))
	}
	for _, c := range cands {
		sum := sha256.Sum256([]byte(c))
		ids = append(ids, hex.EncodeToString(sum[:]))
	}
	return ids
}

// GeminiChat: the newest Gemini chat of folder (last 5 requests, reply shortened).
func GeminiChat(home, folder string) (ChatSummary, bool) {
	for _, id := range projectDirs(home, folder) {
		for _, f := range geminiChatFiles(filepath.Join(home, "tmp", id, "chats")) {
			if c, ok := parseGemini(f); ok {
				sum := summary(c.ID, c.Title, c.Asks, c.Reply)
				sum.Folder, sum.MTime, sum.Path = folder, c.MTime, c.Path
				return sum, true
			}
		}
	}
	return ChatSummary{}, false
}

// GeminiChats: up to limit Gemini chats of an account home (all if limit <= 0), newest first, with
// all requests. The folder comes from projects.json; chats stored under a hash (older releases)
// have no folder.
func GeminiChats(home string, limit int) []ChatSummary {
	folders := geminiFolders(home)
	var out []ChatSummary
	for _, f := range geminiAllChatFiles(home) {
		if limit > 0 && len(out) >= limit {
			break
		}
		if c, ok := parseGemini(f); ok {
			c.Folder = folders[filepath.Base(filepath.Dir(filepath.Dir(f)))]
			out = append(out, c)
		}
	}
	return out
}
