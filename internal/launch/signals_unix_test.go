//go:build !windows

package launch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The tool in front must get Ctrl+C (and be able to handle it), while baton survives.
func TestCtrlCReachesChild(t *testing.T) {
	// The child reports its own pid through a file: reading cmd.Process here would race with
	// cmd.Start inside RunForeground (found by go test -race).
	pidFile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancel(context.Background()) // cancel kills the child on every exit path
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `trap "exit 130" INT; echo $$ > "$PIDFILE"; while :; do sleep 0.1; done`)
	cmd.Env = append(os.Environ(), "PIDFILE="+pidFile)
	done := make(chan error, 1)
	go func() { done <- RunForeground(cmd) }()
	pid := 0
	for end := time.Now().Add(5 * time.Second); pid == 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(pidFile); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
	}
	if pid == 0 {
		cancel()
		<-done // the child is gone before the test ends
		t.Fatal("child did not start")
	}
	syscall.Kill(os.Getpid(), syscall.SIGINT) // what the terminal sends to the whole group
	syscall.Kill(pid, syscall.SIGINT)
	select {
	case err := <-done:
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 130 {
			t.Fatalf("child did not handle Ctrl+C: %v", err)
		}
	case <-time.After(5 * time.Second):
		cancel()
		<-done
		t.Fatal("child never got Ctrl+C (did it inherit an ignored SIGINT?)")
	}
	// still alive here: baton itself survived the SIGINT
}
