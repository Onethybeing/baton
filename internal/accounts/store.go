// Package accounts reads, repairs and writes ~/.baton/accounts.json (same format as the PowerShell
// and Node versions) and holds the account rules: folders, names, folder bindings, defaults.
package accounts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// Account is one login: Dir "" means the default ~/.claude; Agent is claude, codex or copilot.
type Account struct {
	Name    string
	Dir     string
	Model   string
	Effort  string
	Folders []string
	Agent   string
	// Separate: shares nothing with the other accounts (chat history, skills, settings, MCP servers),
	// for work and personal accounts that must stay apart. Saved only when true.
	Separate bool
}

func file(p paths.Paths) string { return filepath.Join(p.BatonHome, "accounts.json") }

var (
	reObject  = regexp.MustCompile(`\{[^{}]*\}`)
	reNameDir = regexp.MustCompile(`"name"\s*:\s*"([^"]+)"\s*,\s*"dir"\s*:\s*"((?:[^"\\]|\\.)*)"`)
)

// Load reads the list and repairs it: flattens the old {"value": [...]} shape, drops nameless and
// duplicate (case-insensitive) entries, adds the default account if missing. A damaged file is kept
// as accounts.broken-<time>.json and every entry still readable in it is recovered. A repaired list
// is saved right away.
func Load(p paths.Paths) ([]Account, error) {
	raw, err := fsx.ReadFile(file(p))
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return nil, err
	}
	raw = bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF"))
	var items []any
	recovered := false
	if !missing && len(bytes.TrimSpace(raw)) > 0 {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			items = []any{v}
		} else {
			recovered = true
			backup := filepath.Join(p.BatonHome, fmt.Sprintf("accounts.broken-%s.json", time.Now().Format("20060102-150405")))
			os.WriteFile(backup, raw, 0o644)
			for _, m := range reObject.FindAll(raw, -1) {
				var obj any
				if json.Unmarshal(m, &obj) == nil {
					items = append(items, obj)
				} else if nd := reNameDir.FindSubmatch(m); nd != nil {
					var dir string
					if json.Unmarshal(append(append([]byte{'"'}, nd[2]...), '"'), &dir) != nil {
						dir = string(nd[2])
					}
					items = append(items, map[string]any{"name": string(nd[1]), "dir": dir})
				}
			}
		}
	}
	flat := flatten(items)
	seen := map[string]bool{}
	var clean []Account
	for _, a := range flat {
		k := strings.ToLower(a.Name)
		if seen[k] {
			continue
		}
		seen[k] = true
		clean = append(clean, a)
	}
	hasMain := false
	for _, a := range clean {
		if a.Dir == "" && a.Agent == "claude" {
			hasMain = true
		}
	}
	if !hasMain {
		clean = append([]Account{{Name: "main", Folders: []string{}, Agent: "claude"}}, clean...)
	}
	if recovered || missing || bytes.Contains(raw, []byte(`"value"`)) || !bytes.Contains(raw, []byte(`"agent"`)) || len(clean) != len(flat) {
		if err := Save(p, clean); err != nil {
			return clean, err
		}
	}
	return clean, nil
}

// Raw reads the list without repairing or writing anything (for the status line, which runs several
// times a second): no dedupe, no default account added. Nil if the file is missing or unreadable.
func Raw(p paths.Paths) []Account {
	raw, err := fsx.ReadFile(file(p))
	if err != nil {
		return nil
	}
	var v any
	if json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF")), &v) != nil {
		return nil
	}
	return flatten([]any{v})
}

func flatten(items []any) []Account {
	var out []Account
	for len(items) > 0 {
		x := items[0]
		items = items[1:]
		switch v := x.(type) {
		case []any:
			items = append(append([]any{}, v...), items...)
		case map[string]any:
			if _, hasName := v["name"]; !hasName {
				if inner, ok := v["value"]; ok {
					items = append([]any{inner}, items...)
				}
				continue
			}
			name := strings.TrimSpace(str(v["name"]))
			if name == "" {
				continue
			}
			a := Account{Name: name, Dir: str(v["dir"]), Model: str(v["model"]), Effort: str(v["effort"]), Agent: str(v["agent"]), Folders: []string{}}
			if a.Agent == "" {
				a.Agent = "claude"
			}
			a.Separate, _ = v["separate"].(bool)
			if fs, ok := v["folders"].([]any); ok {
				for _, f := range fs {
					if s := str(f); s != "" {
						a.Folders = append(a.Folders, s)
					}
				}
			}
			out = append(out, a)
		}
	}
	return out
}

func str(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case nil:
		return ""
	default:
		return fmt.Sprint(s)
	}
}

func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// Save writes the list by hand, one record per line, keys in a fixed order.
func Save(p paths.Paths, list []Account) error {
	var b strings.Builder
	b.WriteString("[\n")
	for i, a := range list {
		folders := make([]string, 0, len(a.Folders))
		for _, f := range a.Folders {
			if f != "" {
				folders = append(folders, jsonString(f))
			}
		}
		agent := a.Agent
		if agent == "" {
			agent = "claude"
		}
		sep := ""
		if a.Separate {
			sep = `, "separate": true`
		}
		fmt.Fprintf(&b, `  {"name": %s, "dir": %s, "model": %s, "effort": %s, "folders": [%s], "agent": %s%s}`,
			jsonString(a.Name), jsonString(a.Dir), jsonString(a.Model), jsonString(a.Effort), strings.Join(folders, ", "), jsonString(agent), sep)
		if i < len(list)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("]\n")
	return fsx.WriteAtomic(file(p), []byte(b.String()))
}

// ConfigDir is the account's Claude config folder.
func ConfigDir(p paths.Paths, a Account) string {
	if a.Dir != "" {
		return a.Dir
	}
	return p.ClaudeMain
}

var reEmail = regexp.MustCompile(`"emailAddress"\s*:\s*"([^"]+)"`)

// Email shows who an account is logged in as: the tool name for Codex/Copilot, empty when not logged in.
// Only checks that the credentials file exists; never reads it.
func Email(p paths.Paths, a Account) string {
	if a.Agent != "" && a.Agent != "claude" {
		return a.Agent
	}
	win := runtime.GOOS == "windows"
	jsonFile := filepath.Join(p.UserHome, ".claude.json")
	if a.Dir != "" {
		jsonFile = filepath.Join(a.Dir, ".claude.json")
	}
	if win && !fsx.Exists(filepath.Join(ConfigDir(p, a), ".credentials.json")) {
		return "" // macOS keeps the login in the Keychain, so this check is Windows-only
	}
	b, err := fsx.ReadFile(jsonFile)
	if err != nil {
		return ""
	}
	if m := reEmail.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	if win {
		return "logged in"
	}
	return ""
}

// Label is the account's line in the menus.
func Label(p paths.Paths, a Account, tag string) string {
	var d []string
	for _, s := range []string{a.Model, a.Effort} {
		if s != "" {
			d = append(d, s)
		}
	}
	extra := ""
	if len(d) > 0 {
		extra = "  [" + strings.Join(d, " / ") + "]"
	}
	if a.Agent != "" && a.Agent != "claude" {
		return fmt.Sprintf("%-12s [%s]%s%s", a.Name, a.Agent, extra, tag)
	}
	who := Email(p, a)
	if who == "" {
		who = "(not logged in)"
	}
	return fmt.Sprintf("%-12s %s%s%s", a.Name, who, extra, tag)
}
