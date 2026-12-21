// Package vscode points the Claude Code VS Code extension at a baton account. The extension reads
// CLAUDE_CONFIG_DIR from its claudeCode.environmentVariables setting, which is machine-scoped:
// VS Code honours it only in the user settings, so the choice applies to every window.
package vscode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/Onethybeing/baton/internal/jsonobj"
)

const (
	key = "claudeCode.environmentVariables"
	env = "CLAUDE_CONFIG_DIR"
)

type variable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// SettingsFile is VS Code's user settings.json for goos.
func SettingsFile(goos, home string) string {
	switch goos {
	case "windows":
		if a := os.Getenv("APPDATA"); a != "" {
			return filepath.Join(a, "Code", "User", "settings.json")
		}
		return filepath.Join(home, "AppData", "Roaming", "Code", "User", "settings.json")
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Code", "User", "settings.json")
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "Code", "User", "settings.json")
	}
	return filepath.Join(home, ".config", "Code", "User", "settings.json")
}

// Current is the CLAUDE_CONFIG_DIR the extension gets ("" = none, so ~/.claude).
func Current(raw []byte) (string, error) {
	obj, err := parse(raw)
	if err != nil {
		return "", err
	}
	for _, raw := range vars(obj) {
		if nameOf(raw) == env {
			return valueOf(raw), nil
		}
	}
	return "", nil
}

// Set returns raw with CLAUDE_CONFIG_DIR = dir ("" removes it), other settings and variables
// untouched, the file's indentation kept. changed is false when nothing needed to change.
// A file encoding/json cannot read (comments, trailing commas) is refused, never rewritten.
func Set(raw []byte, dir string) (out []byte, changed bool, err error) {
	obj, err := parse(raw)
	if err != nil {
		return nil, false, err
	}
	old := vars(obj)
	var next []json.RawMessage
	found := false
	for _, raw := range old {
		if nameOf(raw) != env {
			next = append(next, raw) // other entries stay exactly as written
			continue
		}
		found = true
		if dir == "" {
			continue
		}
		if valueOf(raw) == dir {
			next = append(next, raw)
			continue
		}
		v, _ := json.Marshal(variable{env, dir}) // replaced in place, so its position is kept
		next = append(next, v)
	}
	if dir != "" && !found {
		v, _ := json.Marshal(variable{env, dir})
		next = append(next, v)
	}
	if same(old, next) {
		return raw, false, nil
	}
	if len(next) == 0 {
		obj = jsonobj.Del(obj, key)
	} else {
		v, _ := json.Marshal(next)
		obj = jsonobj.Set(obj, key, v)
	}
	var b bytes.Buffer
	if err := json.Indent(&b, jsonobj.Encode(obj), "", indent(raw)); err != nil {
		return nil, false, err
	}
	b.WriteByte('\n')
	return b.Bytes(), true, nil
}

// ManualStep tells the user how to change the setting by hand without losing other variables.
func ManualStep(dir string) string {
	if dir == "" {
		return `Remove only the {"name": "CLAUDE_CONFIG_DIR", ...} entry from "` + key + `"; keep the others.`
	}
	v, _ := json.Marshal(variable{env, dir})
	return `In "` + key + `", add (or replace only the existing CLAUDE_CONFIG_DIR entry with) ` + string(v) + `; keep the others. If the setting is missing: ` + Snippet(dir)
}

// Snippet is the whole setting with only CLAUDE_CONFIG_DIR, for a file that does not have it yet.
func Snippet(dir string) string {
	v, _ := json.Marshal([]variable{{env, dir}})
	k, _ := json.Marshal(key)
	return string(k) + ": " + string(v)
}

func parse(raw []byte) ([]jsonobj.KV, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return []jsonobj.KV{}, nil
	}
	obj, err := jsonobj.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("VS Code's settings.json has comments or other non-JSON syntax, so baton leaves it alone: %w", err)
	}
	return obj, nil
}

func vars(obj []jsonobj.KV) []json.RawMessage {
	var out []json.RawMessage
	if v, ok := jsonobj.Get(obj, key); ok {
		_ = json.Unmarshal(v, &out)
	}
	return out
}

func nameOf(raw json.RawMessage) string {
	var v struct{ Name string }
	_ = json.Unmarshal(raw, &v)
	return v.Name
}

func valueOf(raw json.RawMessage) string {
	var v struct{ Value string }
	_ = json.Unmarshal(raw, &v)
	return v.Value
}

func same(a, b []json.RawMessage) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if string(a[i]) != string(b[i]) {
			return false
		}
	}
	return true
}

var reIndent = regexp.MustCompile(`\n([ \t]+)"`)

// indent: the file's own indentation (VS Code writes 4 spaces), 4 spaces for a new file.
func indent(raw []byte) string {
	if m := reIndent.FindSubmatch(raw); m != nil {
		return string(m[1])
	}
	return "    "
}
