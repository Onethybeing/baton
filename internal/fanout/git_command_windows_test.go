//go:build windows

package fanout

import (
	"testing"
)

func TestGitCommandHidesWindow(t *testing.T) {
	cmd := gitCommand(t.TempDir(), "status", "--porcelain")
	if cmd.SysProcAttr == nil {
		t.Fatal("git command has no Windows process attributes")
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("git command must hide its console window")
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatal("git command must use CREATE_NO_WINDOW")
	}
}
