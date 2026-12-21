//go:build windows

package agents

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// hide: a background helper (no console of its own, e.g. inside a fan-out worker) must not make
// Windows open a Terminal window. Keeps a cmd.exe command line set by Command.
func hide(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
