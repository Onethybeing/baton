// Package ledger is a project's shared memory across agents and accounts (`baton note`,
// `baton context`): decisions, todos, gotchas, notes, and one line per handoff. Every tool reads the
// same entries, so a chain like Claude -> Codex -> Gemini keeps what was decided and why.
// Stored in ~/.baton/context/<project>.jsonl (outside the repo), keyed by the git root so all
// subfolders of a repo share it.
package ledger

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// Kinds an entry can have; "done" closes a todo by its number.
var Kinds = []string{"decision", "todo", "done", "drop", "gotcha", "note", "handoff"}

// How many entries of each section Render shows (newest first; open todos are all kept up to MaxTodos).
const (
	MaxDecisions = 15
	MaxTodos     = 20
	MaxGotchas   = 10
	MaxNotes     = 5
	MaxHandoffs  = 8
	maxText      = 300
)

// Entry is one line of the ledger. ID is its 1-based position.
type Entry struct {
	ID   int    `json:"-"`
	T    int64  `json:"t"`              // unix ms
	Kind string `json:"kind"`           // see Kinds
	By   string `json:"by,omitempty"`   // "claude (work)", "you", ...
	Text string `json:"text,omitempty"` // the fact
	Ref  int    `json:"ref,omitempty"`  // ID of the entry closed or dropped
}

var reNotWord = regexp.MustCompile(`[^a-zA-Z0-9]+`)

// Root: the git root of dir, or dir itself outside a repo.
func Root(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		if r := strings.TrimSpace(string(out)); r != "" {
			return filepath.Clean(r)
		}
	}
	return dir
}

// File: where dir's ledger lives.
func File(p paths.Paths, dir string) string {
	root := strings.ToLower(Root(dir))
	key := strings.Trim(reNotWord.ReplaceAllString(root, "-"), "-")
	sum := sha256.Sum256([]byte(root)) // readable name + hash, so api-v2 and api_v2 stay apart
	return filepath.Join(p.BatonHome, "context", fmt.Sprintf("%s-%x.jsonl", key, sum[:4]))
}

// Load reads dir's entries in order (a damaged line is skipped, not fatal).
func Load(p paths.Paths, dir string) []Entry {
	b, err := fsx.ReadFile(File(p, dir))
	if err != nil {
		return nil
	}
	var out []Entry
	for i, line := range strings.Split(string(b), "\n") {
		var e Entry
		if strings.TrimSpace(line) == "" || json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		e.ID = i + 1
		out = append(out, e)
	}
	return out
}

// lock takes f's lock file, so other baton processes wait; the returned func releases it. A lock
// older than 10 s is left over from a crash and is taken over.
func lock(f string) (func(), error) {
	l := f + ".lock"
	for i := 0; ; i++ {
		h, err := os.OpenFile(l, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			h.Close()
			return func() { os.Remove(l) }, nil
		}
		if st, serr := os.Stat(l); serr == nil && time.Since(st.ModTime()) > 10*time.Second {
			os.Remove(l)
			continue
		}
		if i > 1200 { // wait longer than the 10 s after which a crashed writer's lock is taken over
			return nil, fmt.Errorf("%s is locked by another baton process", f)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func appendEntry(p paths.Paths, dir string, e Entry) (int, error) {
	f := File(p, dir)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return 0, err
	}
	unlock, err := lock(f)
	if err != nil {
		return 0, err
	}
	defer unlock()
	old, err := fsx.ReadFile(f)
	if err != nil && !os.IsNotExist(err) {
		return 0, fmt.Errorf("could not read %s, not changing it: %w", f, err) // never replace notes we could not read
	}
	line, err := json.Marshal(e)
	if err != nil {
		return 0, err
	}
	if len(old) > 0 && old[len(old)-1] != '\n' {
		old = append(old, '\n')
	}
	id := strings.Count(string(old), "\n") + 1
	return id, fsx.WriteAtomic(f, append(append(old, line...), '\n'))
}

// Add records a fact of kind (use Done or Drop for references) and returns its number.
func Add(p paths.Paths, dir, kind, text, by string, now time.Time) (int, error) {
	if kind == "done" || kind == "drop" || !valid(kind) {
		return 0, fmt.Errorf("unknown kind %q (use one of: decision, todo, gotcha, note)", kind)
	}
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return 0, fmt.Errorf("nothing to note")
	}
	return appendEntry(p, dir, Entry{T: now.UnixMilli(), Kind: kind, By: by, Text: text})
}

// live applies reference entries without changing the line numbers returned by Load.
func live(p paths.Paths, dir string) []Entry {
	all := Load(p, dir)
	hidden := make(map[int]bool)
	for _, e := range all {
		if e.Kind == "done" || e.Kind == "drop" {
			hidden[e.Ref] = true
		}
	}
	out := all[:0]
	for _, e := range all {
		if e.Kind != "done" && e.Kind != "drop" && !hidden[e.ID] {
			out = append(out, e)
		}
	}
	return out
}

// Done closes todo number id.
func Done(p paths.Paths, dir string, id int, by string, now time.Time) (int, error) {
	for _, e := range Load(p, dir) {
		if e.ID == id {
			if e.Kind != "todo" {
				return 0, fmt.Errorf("#%d is a %s, not a todo", id, e.Kind)
			}
			return appendEntry(p, dir, Entry{T: now.UnixMilli(), Kind: "done", By: by, Ref: id})
		}
	}
	return 0, fmt.Errorf("no entry #%d", id)
}

// Drop hides a live entry from future context and handoffs, keeping its history.
func Drop(p paths.Paths, dir string, id int, by string, now time.Time) (int, error) {
	for _, e := range live(p, dir) {
		if e.ID == id {
			return appendEntry(p, dir, Entry{T: now.UnixMilli(), Kind: "drop", By: by, Ref: id})
		}
	}
	return 0, fmt.Errorf("no entry #%d", id)
}

// OpenTodos: dir's todos not closed yet, oldest first.
func OpenTodos(p paths.Paths, dir string) []Entry {
	all := live(p, dir)
	var out []Entry
	for _, e := range all {
		if e.Kind == "todo" {
			out = append(out, e)
		}
	}
	return out
}

func valid(kind string) bool {
	for _, k := range Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

func short(s string) string {
	if r := []rune(s); len(r) > maxText {
		return string(r[:maxText-1]) + "…"
	}
	return s
}

// Render: dir's context as compact markdown (newest first per section, capped), or "" when empty.
func Render(p paths.Paths, dir string) string {
	all := live(p, dir)
	if len(all) == 0 {
		return ""
	}
	type section struct {
		title, kind string
		max         int
	}
	var b strings.Builder
	for _, s := range []section{{"Decisions", "decision", MaxDecisions}, {"Open todos", "todo", MaxTodos},
		{"Gotchas", "gotcha", MaxGotchas}, {"Notes", "note", MaxNotes}, {"Handoffs", "handoff", MaxHandoffs}} {
		var lines []string
		hidden := 0
		for i := len(all) - 1; i >= 0; i-- {
			e := all[i]
			if e.Kind != s.kind {
				continue
			}
			if len(lines) == s.max {
				hidden++
				continue
			}
			day := time.UnixMilli(e.T).Format("2006-01-02") // local date
			switch s.kind {
			case "todo":
				lines = append(lines, fmt.Sprintf("- #%d %s (%s, %s)", e.ID, short(e.Text), e.By, day))
			case "handoff":
				lines = append(lines, fmt.Sprintf("- %s %s: %s", day, e.By, short(e.Text)))
			default:
				lines = append(lines, fmt.Sprintf("- %s (%s, %s)", short(e.Text), e.By, day))
			}
		}
		if len(lines) == 0 {
			continue
		}
		fmt.Fprintf(&b, "## %s\n%s\n", s.title, strings.Join(lines, "\n"))
		if hidden > 0 {
			fmt.Fprintf(&b, "(%d older not shown)\n", hidden)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// Item is an entry as `baton context --json` shows it, with its number.
type Item struct {
	ID   int    `json:"id"`
	T    int64  `json:"t"`
	By   string `json:"by"` // always present: the documented shape is {id, t, by, text}
	Text string `json:"text"`
}

// Current is the project's memory by section, oldest first, without Render's caps.
type Current struct {
	Decisions []Item `json:"decisions"`
	OpenTodos []Item `json:"open_todos"`
	Gotchas   []Item `json:"gotchas"`
	Notes     []Item `json:"notes"`
	Handoffs  []Item `json:"handoffs"`
}

// Sections: dir's decisions, open todos (closed ones left out), gotchas, notes and handoffs.
// A notes file that exists but cannot be read is an error, not an empty memory.
func Sections(p paths.Paths, dir string) (Current, error) {
	c := Current{Decisions: []Item{}, OpenTodos: []Item{}, Gotchas: []Item{}, Notes: []Item{}, Handoffs: []Item{}}
	if _, err := fsx.ReadFile(File(p, dir)); err != nil && !os.IsNotExist(err) {
		return c, fmt.Errorf("could not read %s: %w", File(p, dir), err)
	}
	all := live(p, dir)
	for _, e := range all {
		it := Item{ID: e.ID, T: e.T, By: e.By, Text: e.Text}
		switch {
		case e.Kind == "decision":
			c.Decisions = append(c.Decisions, it)
		case e.Kind == "todo":
			c.OpenTodos = append(c.OpenTodos, it)
		case e.Kind == "gotcha":
			c.Gotchas = append(c.Gotchas, it)
		case e.Kind == "note":
			c.Notes = append(c.Notes, it)
		case e.Kind == "handoff":
			c.Handoffs = append(c.Handoffs, it)
		}
	}
	return c, nil
}
