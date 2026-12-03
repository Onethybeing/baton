package claude

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// kv is one key of a JSON object; objects are kept as ordered lists so .claude.json keeps its key
// order and every value byte-for-byte (only "mcpServers" is changed).
type kv struct {
	K string
	V json.RawMessage
}

func parseObject(raw []byte) ([]kv, error) {
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF"))))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("not a JSON object")
	}
	var out []kv
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out = append(out, kv{k, v})
	}
	if _, err := dec.Token(); err != nil { // closing brace
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing data")
	}
	return out, nil
}

func encodeObject(o []kv) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(e.K)
		b.Write(k)
		b.WriteByte(':')
		var c bytes.Buffer
		if json.Compact(&c, e.V) == nil {
			b.Write(c.Bytes())
		} else {
			b.Write(e.V)
		}
	}
	b.WriteByte('}')
	return b.Bytes()
}

func get(o []kv, k string) (json.RawMessage, bool) {
	for _, e := range o {
		if e.K == k {
			return e.V, true
		}
	}
	return nil, false
}

func set(o []kv, k string, v json.RawMessage) []kv {
	for i, e := range o {
		if e.K == k {
			o[i].V = v
			return o
		}
	}
	return append(o, kv{k, v})
}

func del(o []kv, k string) []kv {
	out := o[:0:0]
	for _, e := range o {
		if e.K != k {
			out = append(out, e)
		}
	}
	return out
}

func compact(v json.RawMessage) string {
	var c bytes.Buffer
	if json.Compact(&c, v) != nil {
		return string(v)
	}
	return c.String()
}

type mcpAccount struct {
	name, file string
	mtime      int64
	servers    []kv
}

func claudeJSON(p paths.Paths, a accounts.Account) string {
	if a.Dir != "" {
		return filepath.Join(a.Dir, ".claude.json")
	}
	return filepath.Join(p.UserHome, ".claude.json")
}

func servers(obj []kv) []kv {
	raw, ok := get(obj, "mcpServers")
	if !ok {
		return nil
	}
	s, err := parseObject(raw)
	if err != nil {
		return nil
	}
	return s
}

// loadMCP: readable .claude.json files of Claude accounts (unreadable ones are never written).
func loadMCP(p paths.Paths) []mcpAccount {
	list, _ := accounts.Load(p)
	var out []mcpAccount
	for _, a := range list {
		if a.Agent != "claude" {
			continue
		}
		f := claudeJSON(p, a)
		raw, err := fsx.ReadFile(f)
		if err != nil {
			continue
		}
		obj, err := parseObject(raw)
		if err != nil {
			continue
		}
		st, _ := os.Stat(f)
		out = append(out, mcpAccount{a.Name, f, st.ModTime().UnixNano(), servers(obj)})
	}
	return out
}

// saveMCP applies change to the file as it is now (re-read just before writing), so edits a running
// Claude made meanwhile are kept. Writes only when the servers changed.
func saveMCP(acc mcpAccount, change func([]kv) []kv) (bool, error) {
	raw, err := fsx.ReadFile(acc.file)
	if err != nil {
		return false, nil
	}
	obj, err := parseObject(raw)
	if err != nil {
		return false, nil // became unreadable: leave it alone
	}
	before := servers(obj)
	after := change(append([]kv(nil), before...))
	if bytes.Equal(encodeObject(before), encodeObject(after)) {
		return false, nil
	}
	obj = set(obj, "mcpServers", encodeObject(after))
	var out bytes.Buffer
	if err := json.Indent(&out, encodeObject(obj), "", "  "); err != nil {
		return false, err
	}
	return true, fsx.WriteAtomic(acc.file, out.Bytes())
}

type mcpState struct {
	Servers map[string]string `json:"servers"`
}

func stateFile(p paths.Paths) string { return filepath.Join(p.BatonHome, "mcp-state.json") }

func readState(p paths.Paths) map[string]string {
	var s mcpState
	if b, err := fsx.ReadFile(stateFile(p)); err == nil {
		json.Unmarshal(b, &s)
	}
	if s.Servers == nil {
		s.Servers = map[string]string{}
	}
	return s.Servers
}

func writeState(p paths.Paths, m map[string]string) error {
	b, _ := json.MarshalIndent(mcpState{m}, "", "  ")
	return fsx.WriteAtomic(stateFile(p), b)
}

// SyncMCP gives every Claude account every user-level MCP server (union). For a server whose
// settings differ, the copy that changed since the last sync wins (newest file if several changed).
// Never deletes a server. Returns the accounts that were updated.
func SyncMCP(p paths.Paths) (updated []string, errs []error) {
	accs := loadMCP(p)
	if len(accs) < 2 {
		return nil, nil
	}
	state := readState(p)
	var names []string
	seen := map[string]bool{}
	for _, a := range accs {
		for _, s := range a.servers {
			if !seen[s.K] {
				seen[s.K] = true
				names = append(names, s.K)
			}
		}
	}
	var merged []kv
	newState := map[string]string{}
	for _, n := range names {
		type have struct {
			mtime int64
			str   string
		}
		var all, changed []have
		for _, a := range accs {
			if v, ok := get(a.servers, n); ok {
				h := have{a.mtime, compact(v)}
				all = append(all, h)
				if h.str != state[n] {
					changed = append(changed, h)
				}
			}
		}
		pick := all
		if len(changed) > 0 {
			pick = changed
		}
		sort.SliceStable(pick, func(i, j int) bool { return pick[i].mtime > pick[j].mtime })
		merged = append(merged, kv{n, json.RawMessage(pick[0].str)})
		newState[n] = pick[0].str
	}
	for _, a := range accs {
		ok, err := saveMCP(a, func(s []kv) []kv {
			for _, m := range merged {
				s = set(s, m.K, m.V)
			}
			return s
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("MCP sync: could not update %s: %w", a.name, err))
		} else if ok {
			updated = append(updated, a.name)
		}
	}
	if err := writeState(p, newState); err != nil {
		errs = append(errs, err)
	}
	return updated, errs
}

// ListMCP: "name  (account, account)" per server, or a single "No user-level MCP servers." line.
func ListMCP(p paths.Paths) []string {
	accs := loadMCP(p)
	set := map[string][]string{}
	for _, a := range accs {
		for _, s := range a.servers {
			set[s.K] = append(set[s.K], a.name)
		}
	}
	if len(set) == 0 {
		return []string{"No user-level MCP servers."}
	}
	var names []string
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = fmt.Sprintf("%s  (%s)", n, strings.Join(set[n], ", "))
	}
	return out
}

// RemoveMCP removes a server from every Claude account; failed lists accounts it could not update.
func RemoveMCP(p paths.Paths, name string) (failed []string, err error) {
	if name == "" {
		return nil, errors.New("usage: baton mcp --remove <server name>")
	}
	for _, a := range loadMCP(p) {
		if _, e := saveMCP(a, func(s []kv) []kv { return del(s, name) }); e != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", a.name, e))
		}
	}
	state := readState(p)
	delete(state, name)
	writeState(p, state)
	if len(failed) > 0 {
		return failed, fmt.Errorf("Could not remove '%s' from: %s. Close those Claude sessions and try again.", name, strings.Join(failed, ", "))
	}
	return nil, nil
}
