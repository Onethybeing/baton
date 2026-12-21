//go:build windows

package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A detached fan-out worker has no console: every helper it starts must ask for no window, or
// Windows opens a Terminal window for it (the flash seen with `opencode session list`).
func TestHelperCommandsHideTheirWindow(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "opencode.cmd"), []byte("@echo off\r\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	oc, err := openCodeCmd(t.Context(), "data", "", "session", "list")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*exec.Cmd{"opencode": oc, "git": gitCmd(t.TempDir(), "status")} {
		if c.SysProcAttr == nil || !c.SysProcAttr.HideWindow || c.SysProcAttr.CreationFlags&createNoWindow == 0 {
			t.Errorf("%s starts with a visible console window", name)
		}
	}
	if !strings.Contains(oc.SysProcAttr.CmdLine, "opencode") {
		t.Error("opencode lost its cmd.exe command line")
	}
}
