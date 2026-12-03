package paths

import (
	"path/filepath"
	"testing"
)

func TestFromEnvOverrides(t *testing.T) {
	bh, uh := t.TempDir(), t.TempDir()
	t.Setenv("BATON_HOME", bh)
	t.Setenv("BATON_USER_HOME", uh)
	p := FromEnv()
	if p.BatonHome != bh || p.UserHome != uh {
		t.Fatalf("got %+v, want BatonHome=%s UserHome=%s", p, bh, uh)
	}
	if p.ClaudeMain != filepath.Join(uh, ".claude") {
		t.Fatalf("ClaudeMain = %s", p.ClaudeMain)
	}
}

func TestFromEnvDefaults(t *testing.T) {
	uh := t.TempDir()
	t.Setenv("BATON_HOME", "")
	t.Setenv("BATON_USER_HOME", uh)
	if got := FromEnv().BatonHome; got != filepath.Join(uh, ".baton") {
		t.Fatalf("BatonHome default = %s, want %s", got, filepath.Join(uh, ".baton"))
	}
}
