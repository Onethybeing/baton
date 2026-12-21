package proc

import (
	"os"
	"testing"
)

func TestAlive(t *testing.T) {
	if !Alive(os.Getpid()) || Alive(-1) || Alive(0) {
		t.Fatal("Alive is wrong for this process or an impossible PID")
	}
}
