//go:build !windows

package launch

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// The tool in front must get Ctrl+C (and be able to handle it), while baton survives.
func TestCtrlCReachesChild(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `trap "exit 130" INT; while :; do sleep 0.1; done`)
	done := make(chan error, 1)
	go func() { done <- RunForeground(cmd) }()
	time.Sleep(500 * time.Millisecond)
	syscall.Kill(os.Getpid(), syscall.SIGINT) // what the terminal sends to the whole group
	syscall.Kill(cmd.Process.Pid, syscall.SIGINT)
	select {
	case err := <-done:
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 130 {
			t.Fatalf("child did not handle Ctrl+C: %v", err)
		}
	case <-time.After(5 * time.Second):
		cmd.Process.Kill()
		t.Fatal("child never got Ctrl+C (did it inherit an ignored SIGINT?)")
	}
	// still alive here: baton itself survived the SIGINT
}
