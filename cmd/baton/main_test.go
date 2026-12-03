package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestVersionCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, &out, &errOut); code != 0 || !strings.HasPrefix(out.String(), "baton ") {
		t.Fatalf("code %d, out %q", code, out.String())
	}
}

func TestAccountsList(t *testing.T) {
	uh := t.TempDir()
	t.Setenv("BATON_USER_HOME", uh)
	t.Setenv("BATON_HOME", uh+"/.baton")
	os.MkdirAll(uh+"/.baton", 0o755)
	os.WriteFile(uh+"/.baton/accounts.json", []byte(`[{"name":"main","dir":"","agent":"claude","folders":["D:\\a","D:\\b"]},{"name":"cx","dir":"X","model":"o3","agent":"codex"}]`), 0o644)
	var out, errOut bytes.Buffer
	if code := run([]string{"accounts", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("code %d: %s", code, errOut.String())
	}
	want := "main\x1f\x1f\x1f\x1f\x1fD:\\a|D:\\b\x1fclaude\ncx\x1fX\x1fo3\x1f\x1fcodex\x1f\x1fcodex\n"
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}
}

func TestUnknownCommandUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"nonsense-cmd"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "usage") {
		t.Fatalf("code %d, err %q", code, errOut.String())
	}
}
