//go:build !windows

package shell

import (
	"path/filepath"

	"github.com/Onethybeing/baton/internal/paths"
)

func documentsDir(p paths.Paths) string { return filepath.Join(p.UserHome, "Documents") }
