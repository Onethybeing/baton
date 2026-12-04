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
	"github.com/Onethybeing/baton/internal/jsonobj"
	"github.com/Onethybeing/baton/internal/paths"
)

type mcpAccount struct {
	name, file string
	mtime      int64
	servers    []jsonobj.KV
}

func claudeJSON(p paths.Paths, a accounts.Account) string {
	if a.Dir != "" {
		return filepath.Join(a.Dir, ".claude.json")
	}
	return filepath.Join(p.UserHome, ".claude.json")
}

func servers(obj []jsonobj.KV) []jsonobj.KV {
	raw, ok := jsonobj.Get(obj, "mcpServers")
	if !ok {
		return nil
	}
	s, err := jsonobj.Parse(raw)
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
		if a.Agent != "claude" || a.Separate {
			continue
		}
		f := claudeJSON(p, a)
		raw, err := fsx.ReadFile(f)
		if err != nil {
			continue
		}
		obj, err := jsonobj.Parse(raw)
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
func saveMCP(acc mcpAccount, change func([]jsonobj.KV) []jsonobj.KV) (bool, error) {
	raw, err := fsx.ReadFile(acc.file)
	if err != nil {
		return false, nil
	}
	obj, err := jsonobj.Parse(raw)
	if err != nil {
		return false, nil // became unreadable: leave it alone
	}
	before := servers(obj)
	after := change(append([]jsonobj.KV(nil), before...))
	if bytes.Equal(jsonobj.Encode(before), jsonobj.Encode(after)) {
		return false, nil
	}
	obj = jsonobj.Set(obj, "mcpServers", jsonobj.Encode(after))
	var out bytes.Buffer
	if err := json.Indent(&out, jsonobj.Encode(obj), "", "  "); err != nil {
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
	var merged []jsonobj.KV
	newState := map[string]string{}
	for _, n := range names {
		type have struct {
			mtime int64
			str   string
		}
		var all, changed []have
		for _, a := range accs {
			if v, ok := jsonobj.Get(a.servers, n); ok {
				h := have{a.mtime, jsonobj.Compact(v)}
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
		merged = append(merged, jsonobj.KV{K: n, V: json.RawMessage(pick[0].str)})
		newState[n] = pick[0].str
	}
	for _, a := range accs {
		ok, err := saveMCP(a, func(s []jsonobj.KV) []jsonobj.KV {
			for _, m := range merged {
				s = jsonobj.Set(s, m.K, m.V)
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
		if _, e := saveMCP(a, func(s []jsonobj.KV) []jsonobj.KV { return jsonobj.Del(s, name) }); e != nil {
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
