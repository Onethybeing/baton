package shell

import (
	"fmt"
	"sort"
	"strings"
)

// Words offered by tab completion: subcommands, then the words after each one.
var completionTree = map[string][]string{
	"":           {"accounts", "agents", "completion", "doctor", "fan", "find", "handoff", "install", "mcp", "memory", "notify", "sessions", "shell-init", "statusline", "usage", "version"},
	"accounts":   {"list", "add", "rename", "remove", "bind", "unbind", "defaults", "--json"},
	"agents":     {"installed", "--fresh"},
	"completion": {"powershell", "bash", "zsh"},
	"doctor":     {"--fix"},
	"fan":        {"new", "accounts", "plan", "start", "status", "watch", "wait", "open", "stop", "collect", "cleanup", "list", "help", "--json"},
	"handoff":    {"--export", "--import"},
	"mcp":        {"--list", "--remove"},
	"memory":     {"sync", "--from", "--write"},
	"notify":     {"on", "off", "test"},
	"shell-init": {"powershell", "bash", "zsh"},
	"usage":      {"--history", "--json"},
}

func completionKeys() []string {
	var keys []string
	for k := range completionTree {
		if k != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// Completion returns the tab-completion script for shell (powershell, bash or zsh).
func Completion(shell string) (string, bool) {
	var b strings.Builder
	switch shell {
	case "powershell":
		b.WriteString("Register-ArgumentCompleter -Native -CommandName baton, cc -ScriptBlock {\n")
		b.WriteString("  param($word, $ast, $pos)\n  $t = @{\n")
		fmt.Fprintf(&b, "    '' = '%s'\n", strings.Join(completionTree[""], " "))
		for _, k := range completionKeys() {
			fmt.Fprintf(&b, "    '%s' = '%s'\n", k, strings.Join(completionTree[k], " "))
		}
		b.WriteString("  }\n  $e = $ast.CommandElements\n  $n = if ($word) { $e.Count - 1 } else { $e.Count }\n")
		b.WriteString("  $key = if ($n -le 1) { '' } else { [string]$e[1] }\n")
		b.WriteString("  if ($n -gt 2 -or -not $t.ContainsKey($key)) { return }\n")
		b.WriteString("  $t[$key] -split ' ' | Where-Object { $_ -like \"$word*\" } | ForEach-Object { [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_) }\n}\n")
	case "bash", "zsh":
		b.WriteString("_baton() {\n  local w=\"\"\n")
		if shell == "bash" {
			b.WriteString("  local cur=\"${COMP_WORDS[COMP_CWORD]}\"\n  if [ \"$COMP_CWORD\" -eq 1 ]; then w=\"" + strings.Join(completionTree[""], " ") + "\"\n")
			b.WriteString("  elif [ \"$COMP_CWORD\" -eq 2 ]; then\n    case \"${COMP_WORDS[1]}\" in\n")
		} else {
			b.WriteString("  if (( CURRENT == 2 )); then w=\"" + strings.Join(completionTree[""], " ") + "\"\n")
			b.WriteString("  elif (( CURRENT == 3 )); then\n    case \"${words[2]}\" in\n")
		}
		for _, k := range completionKeys() {
			fmt.Fprintf(&b, "      %s) w=\"%s\" ;;\n", k, strings.Join(completionTree[k], " "))
		}
		b.WriteString("    esac\n  fi\n")
		if shell == "bash" {
			b.WriteString("  COMPREPLY=($(compgen -W \"$w\" -- \"$cur\"))\n}\ncomplete -F _baton baton\n")
		} else {
			b.WriteString("  compadd -- ${=w}\n}\n(( $+functions[compdef] )) && compdef _baton baton\n") // only when the user's zsh has completion on
		}
	default:
		return "", false
	}
	return b.String(), true
}
