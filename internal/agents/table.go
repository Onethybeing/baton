// Package agents knows the other coding agents (Codex, GitHub Copilot CLI): how to start them, where
// they keep chats, and how to write a handoff note when work moves between tools.
package agents

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// Agent describes one tool's command line (flags read from each tool's --help).
type Agent struct {
	Cmd, HomeEnv, Home string
	HomeIsParent       bool     // HomeEnv names the folder that holds Home (Gemini, OpenCode), not Home itself
	Private            []string // added for accounts other than the tool's default one (OpenCode: own server)
	New                func(prompt string) []string
	Last, Pick         func() []string
	Model, Effort      func(string) []string
}

// Table: the non-Claude agents baton can start.
var Table = map[string]Agent{
	"codex": {
		Cmd: "codex", HomeEnv: "CODEX_HOME", Home: ".codex",
		New: func(p string) []string {
			if p == "" {
				return nil
			}
			return []string{p}
		},
		Last:   func() []string { return []string{"resume", "--last"} },
		Pick:   func() []string { return []string{"resume"} },
		Model:  func(m string) []string { return []string{"--model", m} },
		Effort: func(e string) []string { return []string{"-c", `model_reasoning_effort="` + e + `"`} },
	},
	"gemini": { // flags from the official CLI reference (docs/cli/cli-reference.md)
		Cmd: "gemini", HomeEnv: "GEMINI_CLI_HOME", Home: ".gemini", HomeIsParent: true,
		New: func(p string) []string {
			if p == "" {
				return nil
			}
			return []string{"-i", p}
		},
		Last:  func() []string { return []string{"-r", "latest"} },
		Pick:  func() []string { return nil }, // pick inside Gemini with /resume
		Model: func(m string) []string { return []string{"-m", m} },
	},
	"opencode": { // flags from `opencode --help` (v2.4.4); XDG_DATA_HOME moves its data and logins
		Cmd: "opencode", HomeEnv: "XDG_DATA_HOME", Home: filepath.Join(".local", "share", "opencode"), HomeIsParent: true,
		Private: []string{"--standalone"}, // otherwise it joins the shared background server of the default data folder
		New: func(p string) []string {
			if p == "" {
				return nil
			}
			return []string{"--prompt", p}
		},
		Last: func() []string { return []string{"-c"} },
		Pick: func() []string { return nil }, // pick in OpenCode's own session list
	},
	"copilot": {
		Cmd: "copilot", HomeEnv: "COPILOT_HOME", Home: ".copilot",
		New: func(p string) []string {
			if p == "" {
				return nil
			}
			return []string{"-i", p}
		},
		Last:   func() []string { return []string{"--continue"} },
		Pick:   func() []string { return []string{"--resume"} },
		Model:  func(m string) []string { return []string{"--model", m} },
		Effort: func(e string) []string { return []string{"--reasoning-effort", e} },
	},
}

// Order is the order agents are offered in.
var Order = []string{"claude", "codex", "copilot", "gemini", "opencode"}

// DefaultHome is the agent's own config folder.
func DefaultHome(agent, userHome string) string {
	if xdg := os.Getenv("XDG_DATA_HOME"); agent == "opencode" && xdg != "" {
		return filepath.Join(xdg, "opencode") // the user's own data folder is the default account
	}
	if a, ok := Table[agent]; ok {
		return filepath.Join(userHome, a.Home)
	}
	return filepath.Join(userHome, ".claude")
}

// Launch returns how to start a non-Claude agent: command, the home variable to set, and arguments.
// mode: new | last | pick; dir "" = the tool's default home.
func Launch(agent, dir, model, effort, mode, prompt, userHome string) (string, [2]string, []string) {
	a := Table[agent]
	var args []string
	if model != "" && a.Model != nil {
		args = append(args, a.Model(model)...)
	}
	if effort != "" && a.Effort != nil {
		args = append(args, a.Effort(effort)...)
	}
	switch mode {
	case "last":
		args = append(args, a.Last()...)
	case "pick":
		args = append(args, a.Pick()...)
	default:
		args = append(args, a.New(prompt)...)
	}
	if dir == "" {
		dir = DefaultHome(agent, userHome)
	}
	if accounts.Norm(dir) != accounts.Norm(DefaultHome(agent, userHome)) {
		args = append(args, a.Private...)
	}
	if a.HomeIsParent {
		dir = filepath.Dir(dir)
	}
	return a.Cmd, [2]string{a.HomeEnv, dir}, args
}

var lookPath = exec.LookPath

type installedCache struct {
	Checked int64    `json:"checked"`
	Agents  []string `json:"agents"`
}

// Installed lists the agents on PATH ("claude" first). The answer is cached for 24 h in
// agents-cache.json (looking up three commands costs ~0.3 s on Windows); fresh forces a lookup.
func Installed(p paths.Paths, fresh bool) []string {
	f := filepath.Join(p.BatonHome, "agents-cache.json")
	if !fresh {
		var c installedCache
		if b, err := fsx.ReadFile(f); err == nil && json.Unmarshal(b, &c) == nil && time.Since(time.UnixMilli(c.Checked)) < 24*time.Hour && c.Agents != nil {
			return c.Agents
		}
	}
	out := []string{}
	for _, n := range Order {
		cmd := n
		if a, ok := Table[n]; ok {
			cmd = a.Cmd
		}
		if _, err := lookPath(cmd); err == nil {
			out = append(out, n)
		}
	}
	if b, err := json.Marshal(installedCache{time.Now().UnixMilli(), out}); err == nil {
		os.MkdirAll(p.BatonHome, 0o755)
		fsx.WriteAtomic(f, b)
	}
	return out
}
