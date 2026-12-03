package notify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Onethybeing/baton/internal/paths"
)

func tp(t *testing.T) paths.Paths {
	uh := t.TempDir()
	return paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
}

func TestOnOff(t *testing.T) {
	p := tp(t)
	if Enabled(p) {
		t.Fatal("notifications must be off by default")
	}
	if err := SetEnabled(p, true); err != nil || !Enabled(p) {
		t.Fatalf("on: %v", err)
	}
	SetEnabled(p, false)
	if Enabled(p) {
		t.Fatal("off did not stick")
	}
}

func TestSendOnlyWhenEnabledAndLogged(t *testing.T) {
	p := tp(t)
	log := filepath.Join(t.TempDir(), "notes.log")
	t.Setenv("BATON_NOTIFY_LOG", log)
	Send(p, "baton", "worker 1 done")
	if _, err := os.Stat(log); err == nil {
		t.Fatal("sent while off")
	}
	SetEnabled(p, true)
	Send(p, "baton fan", `worker 1 "done" & $(rm -rf)`)
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), `baton fan: worker 1 "done" & $(rm -rf)`) {
		t.Fatalf("log %q", b)
	}
}

func TestCommandsNeverEmbedText(t *testing.T) {
	title, body := `t'"; calc`, `b'"; calc`
	for _, goos := range []string{"windows", "darwin", "linux"} {
		name, args, env := Command(goos, title, body)
		if name == "" {
			t.Fatalf("%s: no command", goos)
		}
		joined := strings.Join(args, " ")
		if goos == "windows" {
			if strings.Contains(joined, "calc") || !strings.Contains(strings.Join(env, " "), body) {
				t.Fatalf("windows: text must go through env, got args %q env %q", args, env)
			}
		} else if args[len(args)-1] != body {
			t.Fatalf("%s: body must be its own argument: %q", goos, args)
		}
	}
}
