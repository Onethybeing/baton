// Package live lists running Claude Code sessions from the files Claude Code keeps itself
// (<config folder>/sessions/<pid>.json), so it needs no hooks and no background process.
// The .key files beside them are never opened.
package live

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Session is one running Claude Code session.
type Session struct {
	Account  string    `json:"account"`
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Folder   string    `json:"folder"`
	State    string    `json:"state"` // working, running a command, needs permission, asked you, idle
	NeedsYou bool      `json:"needs_you"`
	PID      int       `json:"pid"`
	Updated  time.Time `json:"updated"`
}

// Read lists running sessions in each account's Claude folder (account name -> folder):
// sessions that need you first, then the most recently active.
func Read(dirs map[string]string, alive func(int) bool) []Session {
	var out []Session
	for acc, dir := range dirs {
		for _, f := range listFiles(filepath.Join(dir, "sessions"), ".json") {
			var s struct {
				PID       int    `json:"pid"`
				SessionID string `json:"sessionId"`
				Cwd       string `json:"cwd"`
				Status    string `json:"status"`
				Name      string `json:"name"`
				UpdatedAt int64  `json:"updatedAt"`
			}
			b, err := os.ReadFile(f)
			if err != nil || json.Unmarshal(b, &s) != nil || !alive(s.PID) {
				continue
			}
			x := Session{Account: acc, ID: s.SessionID, Name: s.Name, Folder: s.Cwd, PID: s.PID, Updated: time.UnixMilli(s.UpdatedAt)}
			switch s.Status {
			case "busy":
				x.State = "working"
			case "shell":
				x.State = "running a command"
			case "waiting": // Claude Code waits on a permission prompt
				x.State, x.NeedsYou = "needs permission", true
			default:
				x.State = "idle"
			}
			if !x.NeedsYou && s.SessionID != "" {
				if t := transcript(dir, s.SessionID); t != "" && pendingQuestion(t) {
					x.State, x.NeedsYou = "asked you", true
				}
			}
			out = append(out, x)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].NeedsYou != out[j].NeedsYou {
			return out[i].NeedsYou
		}
		return out[i].Updated.After(out[j].Updated)
	})
	return out
}

// listFiles: files in dir ending in ext. os.ReadDir, not filepath.Glob: account folders may hold
// characters such as [ ] that Glob reads as a pattern.
func listFiles(dir, ext string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ext {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// transcript: the chat file of session id under <dir>/projects/<any project>/, or "".
func transcript(dir, id string) string {
	projects, _ := os.ReadDir(filepath.Join(dir, "projects"))
	for _, p := range projects {
		f := filepath.Join(dir, "projects", p.Name(), id+".jsonl")
		if _, err := os.Stat(f); p.IsDir() && err == nil {
			return f
		}
	}
	return ""
}

// pendingQuestion: the chat's last AskUserQuestion has no answer yet. Only the file's tail is read.
func pendingQuestion(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	const tail = 256 << 10
	if st, err := f.Stat(); err == nil && st.Size() > tail {
		if _, err := f.Seek(st.Size()-tail, io.SeekStart); err != nil {
			return false
		}
	}
	var asked string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20) // chat lines can be large
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.Contains(line, []byte("AskUserQuestion")) && (asked == "" || !bytes.Contains(line, []byte(asked))) {
			continue
		}
		var e struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		var parts []struct {
			Type, ID, Name string
			ToolUseID      string `json:"tool_use_id"`
		}
		if json.Unmarshal(line, &e) != nil || json.Unmarshal(e.Message.Content, &parts) != nil {
			continue
		}
		for _, p := range parts {
			switch {
			case p.Type == "tool_use" && p.Name == "AskUserQuestion":
				asked = p.ID
			case p.Type == "tool_result" && asked != "" && p.ToolUseID == asked:
				asked = ""
			}
		}
	}
	return asked != ""
}
