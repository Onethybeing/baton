// Package shell sets baton up in the user's shells: `baton shell-init` prints the cc and
// claude-<account> commands, and `baton install` adds one profile line, points Claude Code's status
// line at baton and copies the slash commands.
package shell

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/paths"
)

var reSafeName = regexp.MustCompile(`^[a-z0-9_-]+$`)

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// ShellInit prints the shell code that puts baton's folder on PATH and defines cc and one
// claude-<name> command per Claude account (names with other characters are skipped).
// Fish only needs PATH and completions.
func ShellInit(p paths.Paths, shell, exe string) string {
	bin := "."
	if i := strings.LastIndexAny(exe, `/\`); i >= 0 {
		bin = exe[:i] // keeps the path's own separators (filepath.Dir would turn / into \ on Windows)
	}
	if shell == "fish" {
		c, _ := Completion(shell)
		dir := strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(bin)
		return fmt.Sprintf("fish_add_path --path -- '%s'\n", dir) + c
	}
	list, _ := accounts.Load(p)
	var b strings.Builder
	if shell == "powershell" {
		fmt.Fprintf(&b, "if (-not (($env:PATH -split ';') -contains %s)) { $env:PATH = %s + $env:PATH }\n", psQuote(bin), psQuote(bin+";"))
		fmt.Fprintf(&b, "function global:cc { & %s @args }\n", psQuote(exe))
		for _, a := range list {
			if a.Agent != "claude" || !reSafeName.MatchString(a.Name) {
				continue
			}
			set := "Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue"
			if a.Dir != "" {
				set = "$env:CLAUDE_CONFIG_DIR = " + psQuote(a.Dir)
			}
			fmt.Fprintf(&b, "function global:claude-%s { $old = $env:CLAUDE_CONFIG_DIR; $od = $env:CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG; try { %s; $env:CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG = '1'; claude @args } finally { if ($old) { $env:CLAUDE_CONFIG_DIR = $old } else { Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue }; $env:CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG = $od } }\n", a.Name, set)
		}
		c, _ := Completion("powershell")
		return b.String() + c
	}
	fmt.Fprintf(&b, "case \":$PATH:\" in *%s*) ;; *) export PATH=%s:\"$PATH\" ;; esac\n", shQuote(":"+bin+":"), shQuote(bin))
	// no cc here: on macOS/Linux cc is the C compiler
	for _, a := range list {
		if a.Agent != "claude" || !reSafeName.MatchString(a.Name) {
			continue
		}
		if a.Dir == "" {
			fmt.Fprintf(&b, "claude-%s() { (unset CLAUDE_CONFIG_DIR; CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1 claude \"$@\"); }\n", a.Name)
		} else {
			fmt.Fprintf(&b, "claude-%s() { CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1 CLAUDE_CONFIG_DIR=%s claude \"$@\"; }\n", a.Name, shQuote(a.Dir))
		}
	}
	c, _ := Completion(shell)
	return b.String() + c
}
