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
	for _, v := range vars(obj) {
		if v.Name == env {
			return v.Value, nil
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
	var next []variable
	found := false
	for _, v := range old {
		if v.Name == env { // replaced in place (or dropped for ""), so its position is kept
			found = true
			if dir == "" {
				continue
			}
			v.Value = dir
		}
		next = append(next, v)
	}
	if dir != "" && !found {
		next = append(next, variable{env, dir})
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

// Snippet is the setting to paste by hand when Set refuses a file.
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

func vars(obj []jsonobj.KV) []variable {
	var out []variable
	if v, ok := jsonobj.Get(obj, key); ok {
		_ = json.Unmarshal(v, &out)
	}
	return out
}

func same(a, b []variable) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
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
