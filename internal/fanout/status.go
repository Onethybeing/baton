package fanout

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/paths"
)

// LastActions: the worker's last n actions, read from the end of its background log (best effort
// across the three tools' JSON formats).
func LastActions(r *Run, id ID, n int) []string {
	f, err := os.Open(r.LogFile(id))
	if err != nil {
		return nil
	}
	defer f.Close()
	st, _ := f.Stat()
	size := st.Size()
	length := min(size, 64*1024)
	buf := make([]byte, length)
	f.ReadAt(buf, size-length)
	var out []string
	for _, l := range strings.Split(string(buf), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		var o map[string]any
		if json.Unmarshal([]byte(l), &o) != nil {
			out = append(out, short(l, 90))
			continue
		}
		out = append(out, pick(o)...)
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

func pick(o map[string]any) []string {
	str := func(v any) string { s, _ := v.(string); return s }
	if o["type"] == "assistant" {
		if msg, ok := o["message"].(map[string]any); ok {
			if parts, ok := msg["content"].([]any); ok {
				var out []string
				for _, p := range parts {
					pm, _ := p.(map[string]any)
					switch str(pm["type"]) {
					case "tool_use":
						in, _ := pm["input"].(map[string]any)
						target := ""
						for _, k := range []string{"file_path", "command", "pattern", "path", "description"} {
							if target = str(in[k]); target != "" {
								break
							}
						}
						out = append(out, short(str(pm["name"])+" "+target, 90))
					case "text":
						if t := strings.TrimSpace(str(pm["text"])); t != "" {
							out = append(out, short(t, 90))
						}
					}
				}
				return out
			}
		}
	}
	if o["type"] == "result" {
		sub := str(o["subtype"])
		if sub == "" {
			sub = "done"
		}
		return []string{"finished (" + sub + ")"}
	}
	var walk func(v any, depth int) string
	walk = func(v any, depth int) string {
		m, ok := v.(map[string]any)
		if !ok {
			if arr, ok := v.([]any); ok && depth <= 4 {
				for _, x := range arr {
					if r := walk(x, depth+1); r != "" {
						return r
					}
				}
			}
			return ""
		}
		if depth > 4 {
			return ""
		}
		for _, k := range []string{"command", "file_path", "path", "text", "message", "content"} {
			if s := strings.TrimSpace(str(m[k])); s != "" {
				prefix := ""
				if k == "command" {
					prefix = "run "
				} else if strings.Contains(k, "path") {
					prefix = "edit "
				}
				return prefix + str(m[k])
			}
		}
		for _, x := range m {
			if r := walk(x, depth+1); r != "" {
				return r
			}
		}
		return ""
	}
	if r := walk(o, 0); r != "" {
		return []string{short(r, 90)}
	}
	return nil
}

// FilesChanged: files the worker changed (committed since the base, plus uncommitted).
func FilesChanged(r *Run, id ID) int {
	wt := r.Worktree(id)
	if !fileExists(wt) {
		return 0
	}
	set := map[string]bool{}
	if out, err := git(wt, "diff", "--name-only", r.Base); err == nil {
		for _, l := range strings.Split(out, "\n") {
			if l != "" {
				set[l] = true
			}
		}
	}
	if out, err := git(wt, "status", "--porcelain"); err == nil {
		for _, l := range strings.Split(out, "\n") {
			if len(l) > 3 {
				set[l[3:]] = true
			}
		}
	}
	return len(set)
}

var symbols = map[string][2]string{"done": {cG, "✔"}, "working": {cC, "●"}, "in terminal": {cM, "▣"}, "starting": {cC, "…"},
	"failed": {cRed, "✖"}, "stopped": {cY, "■"}, "no result": {cY, "?"}, "planned": {cDim, "·"}}

// Label is a state with its symbol, optionally colored.
func Label(s State, color bool) string {
	sym, ok := symbols[s.Status]
	if !ok {
		sym = [2]string{cDim, "·"}
	}
	if color {
		return sym[0] + sym[1] + " " + s.Status + cR
	}
	return sym[1] + " " + s.Status
}

// Status prints a compact status for the lead.
func Status(p paths.Paths, r *Run, w io.Writer) {
	fmt.Fprintf(w, "run %s · %s\n", r.ID, short(r.Goal, 70))
	active := 0
	for _, t := range r.Tasks {
		s := LiveState(r, t.ID)
		if Active[s.Status] {
			active++
		}
		acc, _ := account(p, t.Account)
		extra := ""
		if s.Note != "" {
			extra = " (" + s.Note + ")"
		}
		if s.Status == "failed" {
			last := "-"
			if a := LastActions(r, t.ID, 1); len(a) > 0 {
				last = a[0]
			}
			extra += "  last log: " + last
		}
		fmt.Fprintf(w, "#%s %s %s %s files:%d%s\n", t.ID, pad(Label(s, false), 14), pad(short(t.Title, 24), 25), pad(acc.Agent+"·"+t.Account, 22), FilesChanged(r, t.ID), extra)
	}
	if active > 0 {
		fmt.Fprintf(w, "%d still running.\n", active)
	} else {
		fmt.Fprintf(w, "All workers stopped. Next: ~/.baton/bin/baton fan collect %s\n", r.ID)
	}
}

// Wait blocks until no worker is active (or timeout), then prints the status.
func Wait(p paths.Paths, r *Run, timeout time.Duration, w io.Writer) {
	end := time.Now().Add(timeout)
	for {
		active := false
		for _, t := range r.Tasks {
			active = active || Active[LiveState(r, t.ID).Status]
		}
		if !active {
			break
		}
		if time.Now().After(end) {
			fmt.Fprintf(w, "Still running after %d min.\n", int(timeout.Minutes()))
			break
		}
		time.Sleep(2 * time.Second)
	}
	Status(p, r, w)
}

// List prints the runs, newest first.
// RunInfo is one run in `baton fan list --json`.
type RunInfo struct {
	ID    string `json:"id"`
	Goal  string `json:"goal"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
}

// Runs: all fan-out runs, newest first.
func Runs(p paths.Paths) []RunInfo {
	out := []RunInfo{}
	runs := listRuns(p)
	for i := len(runs) - 1; i >= 0; i-- {
		r, err := LoadRun(runsDir(p) + string(os.PathSeparator) + runs[i])
		if err != nil {
			continue
		}
		done := 0
		for _, t := range r.Tasks {
			if r.State(t.ID).Status == "done" {
				done++
			}
		}
		out = append(out, RunInfo{runs[i], r.Goal, done, len(r.Tasks)})
	}
	return out
}

func List(p paths.Paths, w io.Writer) {
	runs := Runs(p)
	if len(runs) == 0 {
		fmt.Fprintln(w, "No fan-out runs yet.")
	}
	for _, r := range runs {
		fmt.Fprintf(w, "%s %s %s\n", pad(r.ID, 40), pad(fmt.Sprintf("%d/%d done", r.Done, r.Total), 10), short(r.Goal, 50))
	}
}
