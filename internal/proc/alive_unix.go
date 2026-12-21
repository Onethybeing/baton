//go:build !windows

// Package proc answers questions about other processes.
package proc

import "syscall"

// Alive reports whether a process with this PID is running.
func Alive(pid int) bool {
	if pid <= 0 || pid > 1<<31-1 { // larger values would wrap (1<<32 becomes kill(0, 0))
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
