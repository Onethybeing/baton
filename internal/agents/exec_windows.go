//go:build windows

package agents

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// The last "%dp0%\..." path before %* in an npm shim is the real program:
//
//	"%dp0%\node_modules\@anthropic-ai\claude-code\bin\claude.exe"   %*      (native)
//	"%_prog%"  "%dp0%\node_modules\@openai\codex\bin\codex.js" %*          (node script)
var reShimTarget = regexp.MustCompile(`"%dp0%\\([^"]+)"\s+%\*`)

func resolve(path string, args []string) (*exec.Cmd, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".cmd" && ext != ".bat" {
		return exec.Command(path, args...), nil
	}
	if data, err := os.ReadFile(path); err == nil {
		if m := reShimTarget.FindAllSubmatch(data, -1); len(m) > 0 {
			target := filepath.Join(filepath.Dir(path), string(m[len(m)-1][1]))
			if _, err := os.Stat(target); err == nil {
				switch strings.ToLower(filepath.Ext(target)) {
				case ".exe":
					return exec.Command(target, args...), nil
				case ".js", ".mjs", ".cjs":
					node := filepath.Join(filepath.Dir(path), "node.exe")
					if _, err := os.Stat(node); err != nil {
						if node, err = exec.LookPath("node"); err != nil {
							return nil, fmt.Errorf("%s needs node, which is not on PATH", filepath.Base(path))
						}
					}
					return exec.Command(node, append([]string{target}, args...)...), nil
				}
			}
		}
	}
	// Not an npm shim: cmd.exe has to run it, and cmd.exe expands %VAR% and !VAR! even inside quotes,
	// so refuse arguments it would change instead of passing something else than was typed.
	line := `"` + path + `"`
	for _, a := range args {
		if strings.ContainsAny(a, "%!\"\r\n") {
			return nil, fmt.Errorf("this argument can't be passed safely to %s; leave it out and type it inside the tool: %s", filepath.Base(path), a)
		}
		line += ` "` + a + `"`
	}
	cmd := exec.Command(os.Getenv("ComSpec"))
	if cmd.Path == "" {
		cmd = exec.Command("cmd.exe")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /s /c "` + line + `"`}
	return cmd, nil
}
