//go:build !windows

package share

import "os"

func link(target, at string) error { return os.Symlink(target, at) }

// IsLink reports whether path is a symlink (never follows it).
func IsLink(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.Mode()&os.ModeSymlink != 0
}
