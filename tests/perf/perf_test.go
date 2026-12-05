// Package perf fails CI when baton gets slow or heavy (issue #15). Budgets are generous for shared
// CI machines; the README shows numbers measured on a normal PC.
package perf

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	maxBinary     = 15 << 20 // bytes
	maxStatusline = 150 * time.Millisecond
	maxVersion    = 100 * time.Millisecond
	maxMemoryMB   = 30
)

var exe string

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "perf")
	exe = filepath.Join(dir, "baton")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w", "-o", exe, "../../cmd/baton").CombinedOutput(); err != nil {
		os.Stderr.Write(out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// fastest run time of baton with args (stdin given) over 10 runs, after one warm-up run. The minimum,
// not the median: other work on the machine (e.g. the rest of "go test ./..." in parallel) only ever
// adds time, so the fastest run is the stable estimate of baton's own cost. See Chen, Revels and
// Edelman, "Robust benchmarking in noisy environments" (2016, arXiv:1608.04295), used by Julia's CI.
func fastest(t *testing.T, stdin string, args ...string) (time.Duration, *os.ProcessState) {
	t.Helper()
	home := t.TempDir()
	var times []time.Duration
	var last *os.ProcessState
	for i := 0; i < 11; i++ {
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), "BATON_HOME="+filepath.Join(home, ".baton"), "BATON_USER_HOME="+home, "NO_COLOR=1")
		cmd.Stdin = strings.NewReader(stdin)
		start := time.Now()
		if err := cmd.Run(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if i > 0 {
			times = append(times, time.Since(start))
		}
		last = cmd.ProcessState
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	return times[0], last
}

func TestBinarySize(t *testing.T) {
	st, err := os.Stat(exe)
	if err != nil || st.Size() > maxBinary {
		t.Fatalf("binary is %d bytes (budget %d)", st.Size(), maxBinary)
	}
	t.Logf("binary: %.1f MB", float64(st.Size())/(1<<20))
}

func TestStartupBudget(t *testing.T) {
	d, _ := fastest(t, "", "version")
	t.Logf("baton version: %v", d)
	if d > maxVersion {
		t.Fatalf("baton version took %v (budget %v)", d, maxVersion)
	}
}

func TestStatuslineBudget(t *testing.T) {
	d, ps := fastest(t, `{"session_id":"s","model":{"display_name":"Opus"},"rate_limits":{"five_hour":{"used_percentage":40}}}`, "statusline")
	t.Logf("baton statusline: %v", d)
	if d > maxStatusline {
		t.Fatalf("status line took %v (budget %v)", d, maxStatusline)
	}
	if mb, ok := maxRSSMB(ps); ok {
		t.Logf("baton statusline peak memory: %.1f MB", mb)
		if mb > maxMemoryMB {
			t.Fatalf("status line used %.1f MB (budget %d MB)", mb, maxMemoryMB)
		}
	}
}
