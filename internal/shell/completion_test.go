package shell

import (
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
	if s, _ := Completion("bash"); !strings.Contains(s, "complete -F _baton baton") {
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
