package shell

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	baton "github.com/Onethybeing/baton"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/jsonobj"
	"github.com/Onethybeing/baton/internal/paths"
)

// StatusLineCommand is what Claude Code runs for the status line (it runs it with bash, which
// expands ~ and finds baton.exe on Windows too).
const StatusLineCommand = "~/.baton/bin/baton statusline"

// Options: where Install writes. DefaultOptions fills them for this machine; tests use temp paths.
type Options struct {
	Exe                string   // the baton binary
	PowerShellProfiles []string // Windows PowerShell 5.1 and PowerShell 7 profile.ps1 files
	RCFiles            []string // bash/zsh startup files
}

// DefaultOptions: the running binary, both PowerShell profiles on Windows (Documents may be in
// OneDrive), and on macOS/Linux ~/.bashrc, ~/.zshrc when it exists / zsh is the login shell / on
// macOS, and ~/.bash_profile on macOS (Terminal opens login shells).
func DefaultOptions(p paths.Paths) Options {
	exe, _ := os.Executable()
	o := Options{Exe: exe}
	if runtime.GOOS == "windows" {
		docs := documentsDir(p)
		o.PowerShellProfiles = []string{filepath.Join(docs, "WindowsPowerShell", "profile.ps1"), filepath.Join(docs, "PowerShell", "profile.ps1")}
		return o
	}
	o.RCFiles = []string{filepath.Join(p.UserHome, ".bashrc")}
	zsh := filepath.Join(p.UserHome, ".zshrc")
	if fsx.Exists(zsh) || filepath.Base(os.Getenv("SHELL")) == "zsh" || runtime.GOOS == "darwin" {
		o.RCFiles = append(o.RCFiles, zsh)
	}
	if runtime.GOOS == "darwin" {
		o.RCFiles = append(o.RCFiles, filepath.Join(p.UserHome, ".bash_profile"))
	}
	return o
}

const (
	psLine = `if (Test-Path "$HOME\.baton\bin\baton.exe") { & "$HOME\.baton\bin\baton.exe" shell-init powershell | Out-String | Invoke-Expression }   # baton`
	shLine = `[ -x "$HOME/.baton/bin/baton" ] && eval "$("$HOME/.baton/bin/baton" shell-init %s)"   # baton`
)

// Install sets baton up; safe to run again. Returns lines to show the user.
func Install(p paths.Paths, o Options) ([]string, error) {
	var notes []string
	for _, f := range o.PowerShellProfiles {
		if changed, err := setProfileLine(f, psLine, []string{`.baton\shell.ps1`, `.baton/shell.ps1`}); err != nil {
			return notes, err
		} else if changed {
			notes = append(notes, "Added baton to "+f)
		}
	}
	for _, f := range o.RCFiles {
		sh := "bash"
		if strings.HasSuffix(f, ".zshrc") {
			sh = "zsh"
		}
		if changed, err := setProfileLine(f, fmt.Sprintf(shLine, sh), []string{".baton/baton.sh"}); err != nil {
			return notes, err
		} else if changed {
			notes = append(notes, "Added baton to "+f)
		}
	}
	cmds := filepath.Join(p.ClaudeMain, "commands")
	if err := os.MkdirAll(cmds, 0o755); err != nil {
		return notes, err
	}
	entries, _ := fs.ReadDir(baton.Commands, "commands")
	for _, e := range entries {
		data, _ := fs.ReadFile(baton.Commands, "commands/"+e.Name())
		if err := os.WriteFile(filepath.Join(cmds, e.Name()), data, 0o644); err != nil {
			return notes, err
		}
	}
	skill := filepath.Join(p.ClaudeMain, "skills", "baton-setup")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		return notes, err
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), baton.SetupSkill, 0o644); err != nil {
		return notes, err
	}
	notes = append(notes, "Installed /usage-all, /fanout and the baton-setup skill")
	n, err := setStatusLine(p)
	notes = append(notes, n...)
	if err != nil {
		return notes, err
	}
	n, err = addHook(p, "UserPromptSubmit", "", BudgetHookCommand, "baton budget",
		"Claude now sees its own usage from 50% on, to plan its work (a prompt hook).")
	notes = append(notes, n...)
	if err != nil {
		return notes, err
	}
	n, err = addHook(p, "SessionStart", "startup|clear|compact", ContextHookCommand, "baton context --hook",
		"Claude now starts with the project's shared memory, also after /clear and compaction.")
	notes = append(notes, n...)
	if err != nil {
		return notes, err
	}
	n, err = addHook(p, "Notification", "", NotifyHookCommand, "baton notify --hook",
		"A desktop alert when Claude waits for you (after: baton notify on).")
	return append(notes, n...), err
}

// Hooks baton adds to Claude Code. Both print nothing when there is nothing worth the tokens.
const (
	// BudgetHookCommand runs on every prompt so Claude sees its own account's usage (from 50%).
	BudgetHookCommand = "~/.baton/bin/baton budget --hook"
	// ContextHookCommand loads the project's shared memory when a session starts, after /clear and
	// after compaction (where earlier context is lost), like claude-mem's session-start index.
	ContextHookCommand = "~/.baton/bin/baton context --hook"
	// NotifyHookCommand alerts the desktop when Claude waits for a permission or an answer;
	// it does nothing while notifications are off.
	NotifyHookCommand = "~/.baton/bin/baton notify --hook"
)

// addHook registers command for a Claude Code hook event (with matcher, if not "") in the main
// account's settings.json (shared with the other accounts), keeping every other hook and the key
// order. marker finds an earlier copy, so running install again adds nothing.
func addHook(p paths.Paths, event, matcher, command, marker, done string) ([]string, error) {
	f := filepath.Join(p.ClaudeMain, "settings.json")
	raw, err := fsx.ReadFile(f)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	skip := []string{"settings.json has an unexpected format, not adding the " + event + " hook."}
	obj := []jsonobj.KV{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if obj, err = jsonobj.Parse(raw); err != nil {
			return skip, nil
		}
	}
	hooks := []jsonobj.KV{}
	if v, ok := jsonobj.Get(obj, "hooks"); ok {
		if hooks, err = jsonobj.Parse(v); err != nil {
			return skip, nil
		}
	}
	var groups []any
	if v, ok := jsonobj.Get(hooks, event); ok && json.Unmarshal(v, &groups) != nil {
		return skip, nil
	}
	if cur, _ := json.Marshal(groups); strings.Contains(string(cur), marker) {
		return nil, nil // already there
	}
	group := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command, "timeout": 10}}}
	if matcher != "" {
		group["matcher"] = matcher
	}
	groups = append(groups, group)
	g, _ := json.Marshal(groups)
	hooks = jsonobj.Set(hooks, event, g)
	obj = jsonobj.Set(obj, "hooks", jsonobj.Encode(hooks))
	var out bytes.Buffer
	if err := json.Indent(&out, jsonobj.Encode(obj), "", "  "); err != nil {
		return nil, err
	}
	out.WriteString("\n")
	if err := fsx.WriteAtomic(f, out.Bytes()); err != nil {
		return nil, err
	}
	return []string{done}, nil
}

// setProfileLine removes lines containing any of old (the previous baton versions) and adds line
// once, keeping the file's other lines and line endings.
func setProfileLine(f, line string, old []string) (bool, error) {
	raw, err := os.ReadFile(f)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	nl := "\n"
	if bytes.Contains(raw, []byte("\r\n")) || (len(raw) == 0 && strings.HasSuffix(f, ".ps1")) {
		nl = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	var keep []string
	has := false
	for _, l := range lines {
		drop := false
		for _, o := range old {
			drop = drop || strings.Contains(l, o)
		}
		if strings.Contains(l, "shell-init") && strings.Contains(l, ".baton") {
			if has {
				drop = true
			}
			has = true
		}
		if !drop {
			keep = append(keep, l)
		}
	}
	if !has {
		for len(keep) > 0 && keep[len(keep)-1] == "" {
			keep = keep[:len(keep)-1]
		}
		keep = append(keep, line, "")
	}
	out := strings.Join(keep, nl)
	if out == strings.ReplaceAll(string(raw), "\r\n", "\n") || out == string(raw) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(f, []byte(out), 0o644)
}

// setStatusLine points the main account's status line at baton (settings.json is shared with the
// other accounts, newest copy wins). An existing command is kept and shown after the account tag
// (statusline-inner.txt); the old Node baton command is replaced. Backup: settings.json.bak.
func setStatusLine(p paths.Paths) ([]string, error) {
	f := filepath.Join(p.ClaudeMain, "settings.json")
	raw, err := fsx.ReadFile(f)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	obj := []jsonobj.KV{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if obj, err = jsonobj.Parse(raw); err != nil {
			return []string{fmt.Sprintf("settings.json is not valid JSON, not changing it: %v", err)}, nil
		}
	}
	sl := []jsonobj.KV{}
	if v, ok := jsonobj.Get(obj, "statusLine"); ok {
		if parsed, err := jsonobj.Parse(v); err == nil {
			sl = parsed
		}
	}
	current := ""
	if v, ok := jsonobj.Get(sl, "command"); ok {
		json.Unmarshal(v, &current)
	}
	var notes []string
	switch {
	case current == StatusLineCommand || strings.Contains(current, "baton statusline"):
		return []string{"Status line already set up."}, nil
	case strings.Contains(current, ".baton/statusline.js") || strings.Contains(current, `.baton\statusline.js`):
		notes = append(notes, "Status line moved from the Node version to the baton binary.") // inner command stays as it is
	case current != "":
		if err := fsx.WriteAtomic(filepath.Join(p.BatonHome, "statusline-inner.txt"), []byte(current+"\n")); err != nil {
			return nil, err
		}
		notes = append(notes, "Kept your status line (shown after the account): "+current)
	}
	sl = jsonobj.Set(sl, "type", json.RawMessage(`"command"`))
	cmd, _ := json.Marshal(StatusLineCommand)
	sl = jsonobj.Set(sl, "command", cmd)
	obj = jsonobj.Set(obj, "statusLine", jsonobj.Encode(sl))
	var out bytes.Buffer
	if err := json.Indent(&out, jsonobj.Encode(obj), "", "  "); err != nil {
		return notes, err
	}
	out.WriteString("\n")
	if len(raw) > 0 {
		if err := os.WriteFile(f+".bak", raw, 0o644); err != nil {
			return notes, err
		}
	}
	if err := os.MkdirAll(p.ClaudeMain, 0o755); err != nil {
		return notes, err
	}
	if err := fsx.WriteAtomic(f, out.Bytes()); err != nil {
		return notes, err
	}
	return append(notes, "Status line set to show the active account (backup: settings.json.bak)."), nil
}
