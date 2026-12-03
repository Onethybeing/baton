//go:build windows

package perf

import "os"

// maxRSSMB: Windows doesn't report a finished process's peak memory through os.ProcessState.
func maxRSSMB(ps *os.ProcessState) (float64, bool) { return 0, false }
