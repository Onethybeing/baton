package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestVersionCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, &out, &errOut); code != 0 || !strings.HasPrefix(out.String(), "baton ") {
		t.Fatalf("code %d, out %q", code, out.String())
	}
}

func TestUnknownCommandUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"nonsense-cmd"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "usage") {
		t.Fatalf("code %d, err %q", code, errOut.String())
	}
}
