package shell

import (
	"fmt"
	"sort"
	"strings"
)

// Words offered by tab completion: subcommands, then the words after each one.
var completionTree = map[string][]string{
	"":              {"accounts", "agents", "budget", "completion", "context", "doctor", "export", "fan", "find", "handoff", "install", "mcp", "memory", "note", "notify", "ps", "sessions", "shell-init", "statusline", "usage", "version", "vscode"},
	"accounts":      {"list", "add", "rename", "remove", "bind", "unbind", "defaults", "separate"},
	"agents":        {"installed", "--fresh"},
	"completion":    {"powershell", "bash", "zsh", "fish"},
	"doctor":        {"--fix"},
	"export":        {"--md", "-o"},
	"fan":           {"new", "accounts", "plan", "start", "status", "watch", "wait", "open", "stop", "collect", "cleanup", "list", "help"},
	"handoff":       {"--export", "--import"},
	"mcp":           {"--list", "--remove"},
	"memory":        {"sync", "--from", "--write"},
	"note":          {"decision", "todo", "done", "drop", "gotcha", "note"},
	"notify":        {"on", "off", "test"},
	"shell-init":    {"powershell", "bash", "zsh", "fish"},
	"usage":         {"--history", "--json"},
	"context":       {"--json"},
	"ps":            {"--json"},
	"version":       {"--json"},
	"vscode":        {"off"},
	"accounts list": {"--json"},
	"fan list":      {"--json"},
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

// Completion returns the tab-completion script for shell (powershell, bash, zsh or fish). The word to
// complete is looked up by the words before it ("", "fan", "fan list"); with no match, the shell's
// own file-name completion applies.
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
		b.WriteString("  $key = if ($n -le 1) { '' } elseif ($n -eq 2) { [string]$e[1] } else { \"$($e[1]) $($e[2])\" }\n")
		b.WriteString("  if ($n -gt 3 -or -not $t.ContainsKey($key)) { return }\n")
		b.WriteString("  $t[$key] -split ' ' | Where-Object { $_ -like \"$word*\" } | ForEach-Object { [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_) }\n}\n")
	case "fish":
		// Match the whole command path before the word being completed.
		b.WriteString(`function __baton_at
    set -l words (commandline -opc)
    set -e words[1]
    test (count $words) -eq (count $argv); and test "$words" = "$argv"
end
`)
		fmt.Fprintf(&b, "complete -c baton -f -n __baton_at -a '%s'\n", strings.Join(completionTree[""], " "))
		for _, k := range completionKeys() {
			fmt.Fprintf(&b, "complete -c baton -f -n '__baton_at %s' -a '%s'\n", k, strings.Join(completionTree[k], " "))
		}
	case "bash", "zsh":
		b.WriteString("_baton() {\n  local w=\"\" key=\"-\"\n")
		if shell == "bash" {
			b.WriteString("  local cur=\"${COMP_WORDS[COMP_CWORD]}\"\n")
			b.WriteString("  if [ \"$COMP_CWORD\" -eq 1 ]; then key=\"\"; elif [ \"$COMP_CWORD\" -eq 2 ]; then key=\"${COMP_WORDS[1]}\"; elif [ \"$COMP_CWORD\" -eq 3 ]; then key=\"${COMP_WORDS[1]} ${COMP_WORDS[2]}\"; fi\n")
		} else {
			b.WriteString("  if (( CURRENT == 2 )); then key=\"\"; elif (( CURRENT == 3 )); then key=\"${words[2]}\"; elif (( CURRENT == 4 )); then key=\"${words[2]} ${words[3]}\"; fi\n")
		}
		b.WriteString("  case \"$key\" in\n")
		fmt.Fprintf(&b, "    \"\") w=\"%s\" ;;\n", strings.Join(completionTree[""], " "))
		for _, k := range completionKeys() {
			fmt.Fprintf(&b, "    \"%s\") w=\"%s\" ;;\n", k, strings.Join(completionTree[k], " "))
		}
		b.WriteString("  esac\n")
		if shell == "bash" {
			b.WriteString("  COMPREPLY=($(compgen -W \"$w\" -- \"$cur\"))\n}\ncomplete -o default -F _baton baton\n") // -o default: file names when nothing matches
		} else {
			b.WriteString("  if [[ -n $w ]]; then compadd -- ${=w}; else _files; fi\n}\n(( $+functions[compdef] )) && compdef _baton baton\n") // only when the user's zsh has completion on
		}
	default:
		return "", false
	}
	return b.String(), true
}
