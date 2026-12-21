//go:build windows

// Package proc answers questions about other processes.
package proc

import "golang.org/x/sys/windows"

// Alive reports whether a process with this PID is running.
func Alive(pid int) bool {
	if pid <= 0 || pid > 1<<32-1 { // larger values would wrap around to another PID
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return err == windows.ERROR_ACCESS_DENIED
	}
	defer windows.CloseHandle(h)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}
