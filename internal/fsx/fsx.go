// Package fsx: small file helpers shared by all packages.
package fsx

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"time"
)

// Exists reports whether path exists (file, folder or link).
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// WriteAtomic writes data to a temp file next to path, then renames it over path,
// so readers never see a half-written file.
func WriteAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b := make([]byte, 4)
	rand.Read(b)
	tmp := fmt.Sprintf("%s.%d.%s.tmp", path, os.Getpid(), hex.EncodeToString(b))
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm() // a private file (e.g. 0600 settings) stays private after the rewrite
	}
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil { // WriteFile's mode is reduced by the umask
		os.Remove(tmp)
		return err
	}
	// Windows: rename fails ("Access is denied") while another process has the target open or is
	// replacing it too; retry with a growing delay for up to 2 s.
	var err error
	deadline, wait := time.Now().Add(2*time.Second), 5*time.Millisecond
	for {
		if err = renameReplace(tmp, path); err == nil {
			return nil
		}
		if runtime.GOOS != "windows" || time.Now().After(deadline) {
			break
		}
		time.Sleep(wait)
		if wait < 100*time.Millisecond {
			wait *= 2
		}
	}
	os.Remove(tmp)
	return err
}

// ReadJSONLoose decodes JSON written by any baton version: it strips a UTF-8 BOM and, when v points
// to a slice, also accepts a single object (Windows PowerShell 5.1 writes one-item arrays that way).
func ReadJSONLoose(path string, v any) error {
	data, err := ReadFile(path)
	if err != nil {
		return err
	}
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	trimmed := bytes.TrimSpace(data)
	rv := reflect.ValueOf(v)
	if len(trimmed) > 0 && trimmed[0] == '{' && rv.Kind() == reflect.Pointer && rv.Elem().Kind() == reflect.Slice {
		data = append(append([]byte{'['}, trimmed...), ']')
	}
	return json.Unmarshal(data, v)
}
