package mascot

import (
	"bytes"
	"strings"
	"testing"
)

func asciiOnly(t *testing.T, what string, frames [][]string) {
	for i, f := range frames {
		for _, line := range f {
			for _, r := range stripANSI(line) {
				if r > 126 {
					t.Fatalf("%s frame %d has a non-ASCII rune %q (no emoji)", what, i, r)
				}
			}
		}
	}
}

func TestPassScene(t *testing.T) {
	frames := passFrames("personal", "work")
	if len(frames) < 12 {
		t.Fatalf("only %d frames", len(frames))
	}
	for i, f := range frames {
		if len(f) != len(frames[0]) {
			t.Fatalf("frame %d has %d lines, want %d", i, len(f), len(frames[0]))
		}
	}
	asciiOnly(t, "pass", frames)
	first, last := strings.Join(frames[0], "\n"), strings.Join(frames[len(frames)-1], "\n")
	if !strings.Contains(stripANSI(first), "personal") || !strings.Contains(stripANSI(last), "work has the baton") {
		t.Fatalf("captions:\n%s\n---\n%s", stripANSI(first), stripANSI(last))
	}
	if !strings.Contains(stripANSI(last), `\o/`) {
		t.Fatalf("the first runner should wave at the end:\n%s", stripANSI(last))
	}
}

func TestSplashScene(t *testing.T) {
	frames := splashFrames("1.2.3")
	if len(frames) < 8 {
		t.Fatalf("only %d frames", len(frames))
	}
	asciiOnly(t, "splash", frames)
	if !strings.Contains(stripANSI(strings.Join(frames[len(frames)-1], "\n")), "1.2.3") {
		t.Fatal("version missing")
	}
}

func TestPlayRedrawsInPlaceAndClears(t *testing.T) {
	var b bytes.Buffer
	frames := [][]string{{"a", "b"}, {"c", "d"}}
	play(&b, frames, 0, true, true)
	out := b.String()
	if !strings.Contains(out, "\x1b[2A") || !strings.HasSuffix(out, "\x1b[2A\x1b[J") {
		t.Fatalf("not redrawn in place / cleared: %q", out)
	}
	b.Reset()
	play(&b, frames, 0, false, true)
	if b.Len() != 0 {
		t.Fatalf("disabled animation printed %q", b.String())
	}
}

func TestFits(t *testing.T) {
	if !fits(80, 30, 12) || fits(61, 30, 12) || fits(80, 12, 12) {
		t.Fatal("needs Width+2 columns and one row more than the scene")
	}
}
