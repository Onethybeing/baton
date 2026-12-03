//go:build windows

package shell

import (
	"path/filepath"

	"golang.org/x/sys/windows"

	"github.com/Onethybeing/baton/internal/paths"
)

// documentsDir is the real Documents folder (often redirected to OneDrive), where PowerShell keeps profiles.
func documentsDir(p paths.Paths) string {
	if d, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); err == nil {
		return d
	}
	return filepath.Join(p.UserHome, "Documents")
}
