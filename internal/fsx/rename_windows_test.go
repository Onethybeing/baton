//go:build windows

package fsx

import (
	"os"
	"path/filepath"
	"testing"
	"time"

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
	start := time.Now()
	if err := WriteAtomic(f, []byte(`{"v":2}`)); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatalf("replace waited %v: POSIX rename not used", time.Since(start))
	}
	if b, _ := ReadFile(f); string(b) != `{"v":2}` {
		t.Fatalf("got %s", b)
	}
}
