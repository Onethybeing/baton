package nocolor

import (
	"bytes"
	"os"
	"testing"
)

func TestStripsOnlyColors(t *testing.T) {
	cases := map[string]string{
		"\x1b[32mok\x1b[0m":                "ok\x1b[0m",
		"\x1b[1;31mbold red\x1b[0m":        "\x1b[1mbold red\x1b[0m",
		"\x1b[7msel\x1b[0m":                "\x1b[7msel\x1b[0m",
		"\x1b[38;5;208mx\x1b[38;2;1;2;3my": "xy",
		"\r\x1b[K\x1b]0;title\x07":         "\r\x1b[K\x1b]0;title\x07",
		"\x1b[90m\x1b[48;5;1mdim":          "dim",
		"\x1b[38:5:208mx\x1b[4:3my":        "x\x1b[4:3my",
		"\x1b[;31mreset":                   "\x1b[0mreset",
		"\x1b[1;;31mb":                     "\x1b[1;0mb",
	}
	for in, want := range cases {
		var b bytes.Buffer
		strip(&b).Write([]byte(in))
		if b.String() != want {
			t.Errorf("%q: got %q, want %q", in, b.String(), want)
		}
	}
}

func TestSequenceSplitAcrossWrites(t *testing.T) {
	var b bytes.Buffer
	w := strip(&b)
	for _, part := range []string{"a\x1b", "[3", "2mb\x1b[", "0m"} {
		if n, err := w.Write([]byte(part)); n != len(part) || err != nil {
			t.Fatalf("write %q: %d %v", part, n, err)
		}
	}
	if b.String() != "ab\x1b[0m" {
		t.Fatalf("got %q", b.String())
	}
}

func TestWriterOnlyWhenNoColorIsSet(t *testing.T) {
	var b bytes.Buffer
	t.Setenv("NO_COLOR", "")
	if Writer(&b) != &b {
		t.Fatal("empty NO_COLOR must not change output")
	}
	t.Setenv("NO_COLOR", "1")
	if Writer(&b) == &b || !Enabled() {
		t.Fatal("NO_COLOR=1 must strip colors")
	}
	if _, ok := Writer(os.Stdout).(interface{ Fd() uintptr }); !ok {
		t.Fatal("terminal handle hidden: Bubble Tea could not read the window size")
	}
}
