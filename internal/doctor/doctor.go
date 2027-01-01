// Package doctor checks a baton install and says how to fix each problem (`baton doctor`).
// It only checks that login files exist; it never reads credentials.
package doctor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	baton "github.com/Onethybeing/baton"
	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/share"
	"github.com/Onethybeing/baton/internal/shell"
)

// Status of one check.
type Status int

const (
	OK Status = iota
	Warn
	Fail
)

// Check is one line of the report.
type Check struct {
	Status            Status
	Name, Detail, Fix string
}

// JSONRow is one check for editors and scripts.
type JSONRow struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// JSONRows keeps the order of the human report without its terminal formatting.
func JSONRows(checks []Check) []JSONRow {
	names := map[Status]string{OK: "ok", Warn: "warn", Fail: "fail"}
	rows := make([]JSONRow, len(checks))
	for i, c := range checks {
		rows[i] = JSONRow{Name: c.Name, Status: names[c.Status], Detail: c.Detail}
	}
	return rows
}

var lookPath = exec.LookPath

const fixInstall = "run: ~/.baton/bin/baton install"

// Run performs every check.
func Run(p paths.Paths, o shell.Options) []Check {
	var out []Check
	add := func(s Status, name, detail, fix string) { out = append(out, Check{s, name, detail, fix}) }

	// shell profile: the shell-init line present, no lines of the old PowerShell/Node version
	files := append(append([]string{}, o.PowerShellProfiles...), o.RCFiles...)
	has, old := 0, 0
	for _, f := range files {
		b, _ := os.ReadFile(f)
		s := string(b)
		if strings.Contains(s, "shell-init") && strings.Contains(s, ".baton") {
			has++
		}
		if strings.Contains(s, `.baton\shell.ps1`) || strings.Contains(s, ".baton/shell.ps1") || strings.Contains(s, ".baton/baton.sh") {
			old++
		}
	}
	switch {
	case old > 0:
		add(Fail, "Shell profile", fmt.Sprintf("%d profile(s) still load the old version", old), fixInstall)
	case has == 0:
		add(Fail, "Shell profile", "baton is not loaded by your shell profile", fixInstall)
	case has < len(files):
		add(Warn, "Shell profile", fmt.Sprintf("loaded by %d of %d profiles", has, len(files)), fixInstall)
	default:
		add(OK, "Shell profile", "baton loads in every shell profile", "")
	}

	// status line
	var settings struct {
		StatusLine struct {
			Command string `json:"command"`
		} `json:"statusLine"`
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	b, err := fsx.ReadFile(filepath.Join(p.ClaudeMain, "settings.json"))
	switch {
	case err != nil:
		add(Fail, "Status line", "no ~/.claude/settings.json yet", fixInstall)
	case json.Unmarshal(bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF")), &settings) != nil:
		add(Fail, "Status line", "~/.claude/settings.json is not valid JSON", "fix the file by hand (backup: settings.json.bak)")
	case strings.Contains(settings.StatusLine.Command, "baton statusline"):
		add(OK, "Status line", "shows the active account", "")
	default:
		add(Fail, "Status line", "does not show the account (command: "+orNone(settings.StatusLine.Command)+")", fixInstall)
	}
	if strings.Contains(string(settings.Hooks["UserPromptSubmit"]), "baton budget") {
		add(OK, "Usage reminder", "Claude sees its own usage from 50% on", "")
	} else {
		add(Warn, "Usage reminder", "Claude does not see its own usage (prompt hook missing)", fixInstall)
	}
	if strings.Contains(string(settings.Hooks["SessionStart"]), "baton context --hook") {
		add(OK, "Project memory", "Claude starts with it (also after /clear and compaction)", "")
	} else {
		add(Warn, "Project memory", "not loaded when Claude starts (session hook missing)", fixInstall)
	}

	// slash commands and the setup skill are current
	entries, _ := fs.ReadDir(baton.Commands, "commands")
	stale := []string{}
	for _, e := range entries {
		want, _ := fs.ReadFile(baton.Commands, "commands/"+e.Name())
		got, err := os.ReadFile(filepath.Join(p.ClaudeMain, "commands", e.Name()))
		if err != nil || !bytes.Equal(normalize(got), normalize(want)) {
			stale = append(stale, "/"+strings.TrimSuffix(e.Name(), ".md"))
		}
	}
	if len(stale) > 0 {
		add(Fail, "Slash commands", "missing or out of date: "+strings.Join(stale, ", "), fixInstall)
	} else {
		add(OK, "Slash commands", "/usage-all and /fanout are current", "")
	}
	if got, err := os.ReadFile(filepath.Join(p.ClaudeMain, "skills", "baton-setup", "SKILL.md")); err != nil || !bytes.Equal(normalize(got), normalize(baton.SetupSkill)) {
		add(Warn, "Setup skill", "missing or out of date", fixInstall)
	} else {
		add(OK, "Setup skill", "installed", "")
	}

	// binary on PATH
	if exe, err := lookPath("baton"); err != nil {
		add(Warn, "baton on PATH", "not found in this shell", "open a new terminal (the profile line adds it)")
	} else if o.Exe != "" && accounts.Norm(exe) != accounts.Norm(o.Exe) {
		add(Warn, "baton on PATH", "another baton is found first: "+exe, "remove the other copy or put ~/.baton/bin first")
	} else {
		add(OK, "baton on PATH", exe, "")
	}

	// tools
	if _, err := lookPath("claude"); err != nil {
		add(Fail, "Claude Code", "claude is not installed (or not on PATH)", "install Claude Code: https://code.claude.com")
	} else {
		add(OK, "Claude Code", "installed", "")
	}
	if _, err := lookPath("git"); err != nil {
		add(Warn, "git", "not installed: /fanout and handoff notes need it", "install git")
	} else {
		add(OK, "git", "installed (needed by /fanout)", "")
	}

	// accounts
	list, err := accounts.Load(p)
	if err != nil {
		add(Fail, "Accounts", "accounts.json can't be read: "+err.Error(), "run baton once: it keeps a copy and recovers the list")
		return out
	}
	add(OK, "Accounts", fmt.Sprintf("%d account(s)", len(list)), "")
	for _, a := range list {
		name := "Account " + a.Name
		if a.Agent != "claude" {
			cmd := a.Agent
			if t, ok := agents.Table[a.Agent]; ok {
				cmd = t.Cmd
			}
			if _, err := lookPath(cmd); err != nil {
				add(Fail, name, a.Agent+" is not installed (or not on PATH)", "install "+a.Agent+", or remove the account: baton accounts remove "+a.Name+" --yes")
			} else {
				add(OK, name, a.Agent, "")
			}
			continue
		}
		if accounts.Email(p, a) == "" {
			add(Warn, name, "not logged in", "run baton, pick "+a.Name+", type /login (use a private browser window)")
			continue
		}
		if a.Dir != "" {
			missing := 0
			for _, d := range share.Dirs {
				if !share.IsLink(filepath.Join(a.Dir, d)) {
					missing++
				}
			}
			if missing > 0 {
				add(Warn, name, fmt.Sprintf("%d shared folder(s) not linked yet", missing), "start "+a.Name+" once with baton (links are made at launch)")
				continue
			}
		}
		add(OK, name, "ready", "")
	}
	if c, ok := checkChatRetention(p, list); ok {
		out = append(out, c)
	}
	return out
}

type cleanupState int

const (
	cleanupUnset cleanupState = iota
	cleanupSet
	cleanupInvalid
)

// Claude Code defaults to 30 days when cleanupPeriodDays is unset.
const defaultCleanupPeriodDays = 30

func readCleanupPeriodDays(path string) (int, cleanupState) {
	b, err := fsx.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, cleanupUnset
		}
		return 0, cleanupInvalid
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF")), &obj) != nil || obj == nil {
		return 0, cleanupInvalid
	}
	raw, ok := obj["cleanupPeriodDays"]
	if !ok {
		return 0, cleanupUnset
	}
	var v int
	if json.Unmarshal(raw, &v) != nil || v < 1 {
		return 0, cleanupInvalid
	}
	return v, cleanupSet
}

// checkChatRetention warns when any sharing Claude account sets cleanupPeriodDays lower than main,
// because projects/ is linked across sharing accounts.
func checkChatRetention(p paths.Paths, list []accounts.Account) (Check, bool) {
	mainDays, mainState := readCleanupPeriodDays(filepath.Join(p.ClaudeMain, "settings.json"))
	if mainState == cleanupInvalid {
		return Check{}, false
	}
	mainDefault := mainState != cleanupSet
	if mainDefault {
		mainDays = defaultCleanupPeriodDays
	}

	type shorter struct {
		name string
		days int
	}
	var hits []shorter
	for _, a := range list {
		if a.Agent != "" && a.Agent != "claude" {
			continue
		}
		if a.Dir == "" || accounts.Norm(a.Dir) == accounts.Norm(p.ClaudeMain) {
			continue
		}
		if accounts.Norm(share.ChatPaths(p, a).ClaudeMain) != accounts.Norm(p.ClaudeMain) {
			continue
		}
		days, st := readCleanupPeriodDays(filepath.Join(a.Dir, "settings.json"))
		if st == cleanupSet && days < mainDays {
			hits = append(hits, shorter{name: a.Name, days: days})
		}
	}
	if len(hits) == 0 {
		return Check{}, false
	}

	mainLabel := strconv.Itoa(mainDays)
	if mainDefault {
		mainLabel += " (default)"
	}
	var detail, fix string
	if len(hits) == 1 {
		detail = fmt.Sprintf("%s sets cleanupPeriodDays to %s (main: %s); projects/ is shared, so shorter retention can remove shared chats for all sharing accounts",
			hits[0].name, strconv.Itoa(hits[0].days), mainLabel)
		fix = fmt.Sprintf("raise cleanupPeriodDays in %s's settings.json to at least %s, or run: baton accounts separate %s on",
			hits[0].name, strconv.Itoa(mainDays), hits[0].name)
	} else {
		parts := make([]string, len(hits))
		for i, h := range hits {
			parts[i] = fmt.Sprintf("%s (%s)", h.name, strconv.Itoa(h.days))
		}
		detail = fmt.Sprintf("%s set cleanupPeriodDays lower than main (%s); projects/ is shared, so shorter retention can remove shared chats for all sharing accounts",
			strings.Join(parts, ", "), mainLabel)
		fix = fmt.Sprintf("raise cleanupPeriodDays in those accounts' settings.json to at least %s, or separate them with: baton accounts separate <name> on",
			strconv.Itoa(mainDays))
	}
	return Check{Status: Warn, Name: "Chat retention", Detail: detail, Fix: fix}, true
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func normalize(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }

// NeedsInstall reports whether `baton install` would fix something (a failure or a warning).
func NeedsInstall(checks []Check) bool {
	for _, c := range checks {
		if c.Status != OK && c.Fix == fixInstall {
			return true
		}
	}
	return false
}

// Failed reports whether any check failed.
func Failed(checks []Check) bool {
	for _, c := range checks {
		if c.Status == Fail {
			return true
		}
	}
	return false
}

// Print writes the report.
func Print(w io.Writer, checks []Check) {
	sym := map[Status]string{OK: "\x1b[32m✔\x1b[0m", Warn: "\x1b[33m!\x1b[0m", Fail: "\x1b[31m✖\x1b[0m"}
	for _, c := range checks {
		fmt.Fprintf(w, " %s %-22s %s\n", sym[c.Status], c.Name, c.Detail)
		if c.Fix != "" && c.Status != OK {
			fmt.Fprintf(w, "   \x1b[2m→ %s\x1b[0m\n", c.Fix)
		}
	}
}
