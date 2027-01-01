package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/vscode"
)

// vscodeUsage is the usage line `baton vscode --help` prints.
const vscodeUsage = "usage: baton vscode [<account>|off]"

// baton vscode [<account>|main|off]: which Claude account the VS Code extension uses, or set it.
// VS Code applies this setting in the user settings only, so it covers every window.
func cmdVSCode(args []string, out, errOut io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(errOut, vscodeUsage)
		return 2
	}
	p := paths.FromEnv()
	list, err := accounts.Load(p)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	file := vscode.SettingsFile(runtime.GOOS, p.UserHome)
	raw, err := fsx.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		fmt.Fprintln(errOut, err)
		return 1
	}
	if len(args) == 0 {
		dir, err := vscode.Current(raw)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintf(out, "The Claude Code extension in VS Code uses '%s'.\n", accountOfDir(p, list, dir))
		return 0
	}
	name := args[0]
	var dir string
	if name != "off" && name != "main" {
		acc, ok := findAccount(list, name)
		switch {
		case !ok:
			fmt.Fprintf(errOut, "no account '%s' (see baton accounts list)\n", name)
			return 1
		case acc.Agent != "" && acc.Agent != "claude":
			fmt.Fprintf(errOut, "'%s' is a %s account; the VS Code extension runs Claude Code\n", name, acc.Agent)
			return 1
		}
		if !sameDir(acc.Dir, p.ClaudeMain) {
			dir = acc.Dir
		}
		name = acc.Name
	} else {
		name = "main"
	}
	next, changed, err := vscode.Set(raw, dir)
	if err != nil {
		fmt.Fprintf(errOut, "%v\nChange %s yourself:\n  %s\n", err, file, vscode.ManualStep(dir))
		return 1
	}
	if changed {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if err := fsx.WriteAtomic(file, next); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
	}
	fmt.Fprintf(out, "The Claude Code extension in VS Code now uses '%s' (every window: VS Code applies this setting per machine).\nReload VS Code to switch: Ctrl+Shift+P, \"Developer: Reload Window\".\n", name)
	return 0
}

func findAccount(list []accounts.Account, name string) (accounts.Account, bool) {
	for _, a := range list {
		if strings.EqualFold(a.Name, name) {
			return a, true
		}
	}
	return accounts.Account{}, false
}

// accountOfDir names the account a CLAUDE_CONFIG_DIR value belongs to ("" = main).
func accountOfDir(p paths.Paths, list []accounts.Account, dir string) string {
	if dir == "" || sameDir(dir, p.ClaudeMain) {
		return "main"
	}
	for _, a := range list {
		if a.Dir != "" && sameDir(a.Dir, dir) {
			return a.Name
		}
	}
	return dir + " (not a baton account)"
}

func sameDir(a, b string) bool {
	return a != "" && b != "" && accounts.Norm(a) == accounts.Norm(b)
}
