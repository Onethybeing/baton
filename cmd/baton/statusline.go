package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/statusline"
)

// statuslineUsage is the usage line `baton statusline --help` prints.
const statuslineUsage = "usage: baton statusline   (Claude Code runs it; the status JSON comes on stdin)"

// baton statusline: Claude Code's status line command (reads the status JSON on stdin).
func cmdStatusline(in io.Reader, out, errOut io.Writer) int {
	data, _ := io.ReadAll(in)
	if err := statusline.Run(paths.FromEnv(), data, os.Getenv, out); err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	return 0
}
