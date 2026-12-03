//go:build windows

package main

import "golang.org/x/sys/windows"

// enableVT turns on ANSI colors in classic Windows consoles (Windows Terminal has them already).
func enableVT() {
	h := windows.Handle(windows.Stdout)
	var mode uint32
	if windows.GetConsoleMode(h, &mode) == nil {
		windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
}
