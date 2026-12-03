//go:build !windows

package fsx

import "os"

// renameReplace moves tmp over path (atomic on POSIX filesystems, even with readers).
func renameReplace(tmp, path string) error { return os.Rename(tmp, path) }
