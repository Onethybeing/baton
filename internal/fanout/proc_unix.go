//go:build !windows

package fanout

import (
	"os/exec"
	"syscall"
)

// startDetached: own session, so the wrapper survives the terminal or tool that started it.
func startDetached(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

func hideWindow(cmd *exec.Cmd) {}

func killTree(pid int) {
	if pid <= 0 {
		return
	}
	if syscall.Kill(-pid, syscall.SIGTERM) != nil { // the wrapper leads its own process group
		syscall.Kill(pid, syscall.SIGTERM)
	}
}
