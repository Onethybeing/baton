//go:build windows

package statusline

import (
	"context"
	"os/exec"
	"syscall"
)

// shellCommand runs a command line through cmd.exe exactly as typed (no Go argument quoting).
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /s /c "` + command + `"`}
	return cmd
}
