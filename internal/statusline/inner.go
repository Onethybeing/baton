package statusline

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// InnerTimeout bounds the user's own status line command, so a hung script can't freeze the bar.
var InnerTimeout = 5 * time.Second

// bashPath: bash as Claude Code uses it (Git Bash on Windows, never WSL's bash.exe); empty if none.
func bashPath() string {
	if runtime.GOOS != "windows" {
		if _, err := os.Stat("/bin/bash"); err == nil {
			return "/bin/bash"
		}
		return ""
	}
	cands := []string{os.Getenv("CLAUDE_CODE_GIT_BASH_PATH"), `C:\Program Files\Git\bin\bash.exe`, `C:\Program Files (x86)\Git\bin\bash.exe`}
	if git, err := exec.LookPath("git"); err == nil {
		cands = append(cands, filepath.Join(filepath.Dir(git), "..", "bin", "bash.exe"))
	}
	for _, c := range cands {
		if c != "" {
			if _, err := os.Stat(c); err == nil {
				return c
			}
		}
	}
	return ""
}

// runInner runs the user's previous status line command with the same input; returns its stdout.
func runInner(command string, input []byte) string {
	ctx, cancel := context.WithTimeout(context.Background(), InnerTimeout)
	defer cancel()
	var cmd *exec.Cmd
	if bash := bashPath(); bash != "" {
		cmd = exec.CommandContext(ctx, bash, "-c", command)
	} else {
		cmd = shellCommand(ctx, command)
	}
	cmd.Stdin = bytes.NewReader(input)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.WaitDelay = 200 * time.Millisecond // don't wait for grandchildren holding the pipe after a timeout
	cmd.Run()
	if ctx.Err() != nil {
		return ""
	}
	return out.String()
}
