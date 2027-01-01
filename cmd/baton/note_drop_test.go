package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestNoteDrop(t *testing.T) {
	sandbox(t)
	t.Chdir(t.TempDir())
	var out, errs bytes.Buffer
	check := func(want int, args ...string) string {
		t.Helper()
		out.Reset()
		errs.Reset()
		if code := run(args, &out, &errs); code != want {
			t.Fatalf("%v: got %d, want %d: %s %s", args, code, want, &out, &errs)
		}
		return out.String()
	}
	check(0, "note", "todo", "remove me")
	check(0, "note", "decision", "keep me")
	check(0, "note", "drop", "#1")
	for _, flag := range [][]string{nil, {"--json"}, {"--hook"}} {
		got := check(0, append([]string{"context"}, flag...)...)
		if strings.Contains(got, "remove me") || !strings.Contains(got, "keep me") {
			t.Errorf("%v: %s", flag, got)
		}
	}
	check(1, "note", "drop", "99")
	check(1, "note", "drop", "1")
	check(1, "note", "drop", "3")
	check(2, "note", "drop")
	check(2, "note", "drop", "x")
	check(2, "note", "drop", "2", "3")
	check(0, "note", "drop", "2")
	if got := check(0, "context", "--hook"); got != "" {
		t.Errorf("empty hook: %q", got)
	}
}
