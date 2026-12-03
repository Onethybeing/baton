package fsx

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestReadJSONLooseBOMAndSingleObject(t *testing.T) {
	f := filepath.Join(t.TempDir(), "a.json")
	os.WriteFile(f, []byte("\xEF\xBB\xBF"+`{"name":"O'Brien"}`), 0o644)
	var v []map[string]any
	if err := ReadJSONLoose(f, &v); err != nil {
		t.Fatal(err)
	}
	if len(v) != 1 || v[0]["name"] != "O'Brien" {
		t.Fatalf("got %v", v)
	}
}

func TestReadJSONLooseArray(t *testing.T) {
	f := filepath.Join(t.TempDir(), "a.json")
	os.WriteFile(f, []byte(`[{"name":"a"},{"name":"b"}]`), 0o644)
	var v []map[string]any
	if err := ReadJSONLoose(f, &v); err != nil || len(v) != 2 {
		t.Fatalf("got %v, %v", v, err)
	}
}

func TestWriteAtomicNoPartialFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "state.json")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			data, _ := json.Marshal(map[string]string{"blob": string(bytes.Repeat([]byte{byte('a' + i)}, 1<<20))})
			if err := WriteAtomic(f, data); err != nil {
				t.Error(err)
			}
		}(i)
	}
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if b, err := ReadFile(f); err == nil { // shares delete on Windows, so renames can replace it meanwhile
				var m map[string]string
				if json.Unmarshal(b, &m) != nil {
					t.Error("read a partial file")
					return
				}
			}
			// a reader that never pauses keeps the file open almost all the time and starves Windows
			// renames; real readers (status line, menus) read far less often than this
			time.Sleep(time.Millisecond)
		}
	}()
	wg.Wait()
	close(stop)
	b, _ := os.ReadFile(f)
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil || len(m["blob"]) != 1<<20 {
		t.Fatalf("final file invalid: %v", err)
	}
	if left, _ := filepath.Glob(f + ".*.tmp"); len(left) > 0 {
		t.Fatalf("temp files left: %v", left)
	}
}
