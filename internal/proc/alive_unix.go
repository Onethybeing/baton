//go:build !windows

// Package proc answers questions about other processes.
package proc

import "syscall"

// Alive reports whether a process with this PID is running.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
