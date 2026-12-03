// Package paths holds every folder baton uses, so tests can point them at temp folders.
package paths

import (
	"os"
	"path/filepath"
)

// Paths: BatonHome = ~/.baton (data), UserHome = the OS home, ClaudeMain = UserHome/.claude (default account).
type Paths struct {
	BatonHome  string
	UserHome   string
	ClaudeMain string
}

// FromEnv reads BATON_HOME and BATON_USER_HOME; empty values fall back to ~/.baton and the OS home.
func FromEnv() Paths {
	uh := os.Getenv("BATON_USER_HOME")
	if uh == "" {
		uh, _ = os.UserHomeDir()
	}
	bh := os.Getenv("BATON_HOME")
	if bh == "" {
		bh = filepath.Join(uh, ".baton")
	}
	return Paths{BatonHome: bh, UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
}
