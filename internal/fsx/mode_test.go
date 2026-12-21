package fsx

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteAtomicKeepsMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix permission bits")
	}
	f := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(f, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(f, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(f); st.Mode().Perm() != 0o600 {
		t.Fatalf("a private file became %v after a rewrite", st.Mode().Perm())
	}
}
