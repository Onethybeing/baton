//go:build !windows

package fsx

import "os"

// ReadFile is os.ReadFile; renames never conflict with open files outside Windows.
func ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
