//go:build !windows

package launch

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestCtrlCReachesChild(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `trap "exit 130" INT; while :; do sleep 0.1; done`)
	go func() {
		time.Sleep(500 * time.Millisecond)
		syscall.Kill(os.Getpid(), syscall.SIGINT) // what the terminal sends to the whole group
		syscall.Kill(cmd.Process.Pid, syscall.SIGINT)
	}()
	err := runForeground(cmd)
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 130 {
		t.Fatalf("child did not get Ctrl+C: %v", err)
	}
	// still alive here: baton ignored the signal
}
