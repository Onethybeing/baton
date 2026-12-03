package agents

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const npmShim = "@ECHO off\r\nGOTO start\r\n:find_dp0\r\nSET dp0=%~dp0\r\nEXIT /b\r\n:start\r\nSETLOCAL\r\nCALL :find_dp0\r\n\r\n" +
	"IF EXIST \"%dp0%\\node.exe\" (\r\n  SET \"_prog=%dp0%\\node.exe\"\r\n) ELSE (\r\n  SET \"_prog=node\"\r\n  SET PATHEXT=%PATHEXT:;.JS;=;%\r\n)\r\n\r\n" +
	"endLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & \"%_prog%\"  \"%dp0%\\node_modules\\fake\\echo.js\" %*\r\n"

func TestShimArgsVerbatim(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("npm .cmd shims are Windows-only")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	bin := t.TempDir()
	os.MkdirAll(filepath.Join(bin, "node_modules", "fake"), 0o755)
	os.WriteFile(filepath.Join(bin, "node_modules", "fake", "echo.js"), []byte(`process.stdout.write(JSON.stringify(process.argv.slice(2)))`), 0o644)
	os.WriteFile(filepath.Join(bin, "fakeagent.cmd"), []byte(npmShim), 0o644)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	arg := `fix the 100% "quoted" bug & more ^ | <x> !y!`
	cmd, err := Command("fakeagent", []string{arg, "--model", "opus"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	json.Unmarshal(out, &got)
	if len(got) != 3 || got[0] != arg || got[2] != "opus" {
		t.Fatalf("got %q", out)
	}
}

func TestShimFallbackRefusesPercent(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only")
	}
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "plain.cmd"), []byte("@echo %*\r\n"), 0o644)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := Command("plain", []string{"100% done"}); err == nil || !strings.Contains(err.Error(), "can't be passed safely") {
		t.Fatalf("got %v", err)
	}
	cmd, err := Command("plain", []string{"safe words", "x"})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := cmd.Output()
	if !strings.Contains(string(out), "safe words") {
		t.Fatalf("fallback output %q", out)
	}
}

func TestCommandNotFound(t *testing.T) {
	if _, err := Command("definitely-not-a-baton-tool", nil); err == nil {
		t.Fatal("expected an error")
	}
}
