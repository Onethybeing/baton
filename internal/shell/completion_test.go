package shell

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestVersionCompletion(t *testing.T) {
	if !slices.Contains(completionTree["version"], "--json") {
		t.Fatal("version completion missing --json")
	}
}

func TestCompletionScripts(t *testing.T) {
	for _, sh := range []string{"powershell", "bash", "zsh", "fish"} {
		s, ok := Completion(sh)
		if !ok {
			t.Fatalf("%s: not supported", sh)
		}
		for _, w := range []string{"fan", "accounts", "usage", "find", "export", "--md", "-o", "memory", "doctor", "notify", "completion", "collect", "rename", "--json", "--history", "fish"} {
			if !strings.Contains(s, w) {
				t.Errorf("%s script misses %q", sh, w)
			}
		}
	}
	if _, ok := Completion("unknown"); ok {
		t.Fatal("unknown shell accepted")
	}
	if s, _ := Completion("bash"); !strings.Contains(s, "complete -o default -F _baton baton") || !strings.Contains(s, `"accounts list") w="--json"`) {
		t.Fatal("bash: completer not registered")
	}
}

func TestShellInitLoadsCompletion(t *testing.T) {
	p := tp(t)
	for _, sh := range []string{"powershell", "bash", "zsh", "fish"} {
		c := mustCompletion(t, sh)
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
	for _, sh := range []string{"bash", "zsh", "fish"} {
		bin, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		// The script goes in on stdin: a Windows temp path means nothing to WSL's bash.exe.
		cmd := exec.Command(bin, "-n")
		cmd.Stdin = strings.NewReader(mustCompletion(t, sh))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", sh, err, out)
		}
	}
}

func TestFishCompletion(t *testing.T) {
	bin, err := exec.LookPath("fish")
	if err != nil {
		t.Skip("fish not installed")
	}
	cmd := exec.Command(bin, "--no-config")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(ShellInit(tp(t), "fish", "/tmp/it's here/baton") + `
echo > fanout.txt
complete -C 'baton fa'
complete -C 'baton fan col'
complete -C 'baton fan list --j'
complete -C 'baton find fan'
`)
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "fan\ncollect\n--json\nfanout.txt" {
		t.Fatalf("fish completion: %v, output %q", err, out)
	}
}
