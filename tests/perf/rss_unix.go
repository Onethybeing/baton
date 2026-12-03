//go:build !windows

package perf

import (
	"os"
	"runtime"
	"syscall"
)

// maxRSSMB: peak memory of a finished process (Linux reports KB, macOS bytes).
func maxRSSMB(ps *os.ProcessState) (float64, bool) {
	ru, ok := ps.SysUsage().(*syscall.Rusage)
	if !ok {
		return 0, false
	}
	if runtime.GOOS == "darwin" {
		return float64(ru.Maxrss) / (1 << 20), true
	}
	return float64(ru.Maxrss) / 1024, true
}
