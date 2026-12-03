//go:build windows

package fsx

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// A reader that keeps the file open (with FILE_SHARE_DELETE) must not block a replace.
func TestReplaceWhileReaderHoldsFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "s.json")
	os.WriteFile(f, []byte(`{"v":1}`), 0o644)
	p, _ := windows.UTF16PtrFromString(f)
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	// the POSIX rename itself must succeed while the reader holds the file (plain MoveFileEx fails here)
	tmp := f + ".new"
	os.WriteFile(tmp, []byte(`{"v":2}`), 0o644)
	if err := posixRename(tmp, f); err != nil {
		t.Fatalf("POSIX rename failed with a reader open: %v", err)
	}
	if err := WriteAtomic(f, []byte(`{"v":3}`)); err != nil {
		t.Fatal(err)
	}
	if b, _ := ReadFile(f); string(b) != `{"v":3}` {
		t.Fatalf("got %s", b)
	}
}
