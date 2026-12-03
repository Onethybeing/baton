//go:build windows

package shell

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"github.com/Onethybeing/baton/internal/paths"
)

// documentsDir is the real Documents folder (often redirected to OneDrive), where PowerShell keeps profiles.
// With BATON_USER_HOME set (a test or sandbox home) it is <that home>\Documents, never the real one.
func documentsDir(p paths.Paths) string {
	if os.Getenv("BATON_USER_HOME") != "" {
		return filepath.Join(p.UserHome, "Documents")
	}
	if d, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); err == nil {
		return d
	}
	return filepath.Join(p.UserHome, "Documents")
}
