package shell

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompletionScripts(t *testing.T) {
	for _, sh := range []string{"powershell", "bash", "zsh"} {
		s, ok := Completion(sh)
		if !ok {
			t.Fatalf("%s: not supported", sh)
		}
		for _, w := range []string{"fan", "accounts", "usage", "find", "memory", "doctor", "notify", "completion", "collect", "rename", "--json", "--history"} {
			if !strings.Contains(s, w) {
				t.Errorf("%s script misses %q", sh, w)
			}
		}
	}
	if _, ok := Completion("fish"); ok {
		t.Fatal("fish is not supported")
	}
	if s, _ := Completion("bash"); !strings.Contains(s, "complete -o default -F _baton baton") || !strings.Contains(s, `"accounts list") w="--json"`) {
		t.Fatal("bash: completer not registered")
	}
}

func TestShellInitLoadsCompletion(t *testing.T) {
	p := tp(t)
	for _, sh := range []string{"powershell", "bash", "zsh"} {
		c, _ := Completion(sh)
		if !strings.Contains(ShellInit(p, sh, "/x/baton"), c) {
			t.Errorf("%s: shell-init does not load completion", sh)
		}
	}
}

func mustCompletion(t *testing.T, sh string) string {
	c, ok := Completion(sh)
	if !ok {
		t.Fatalf("no completion for %s", sh)
	}
	return c
}

func TestCompletionScriptsParse(t *testing.T) { // runs where the shell exists (zsh on macOS CI, bash on all)
	for _, sh := range []string{"bash", "zsh"} {
		bin, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		f := filepath.Join(t.TempDir(), "c."+sh)
		os.WriteFile(f, []byte(mustCompletion(t, sh)), 0o644)
		if out, err := exec.Command(bin, "-n", f).CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", sh, err, out)
		}
	}
}
