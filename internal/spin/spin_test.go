package spin

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

type buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *buf) Write(p []byte) (int, error) { w.mu.Lock(); defer w.mu.Unlock(); return w.b.Write(p) }
func (w *buf) String() string              { w.mu.Lock(); defer w.mu.Unlock(); return w.b.String() }

func TestSilentWhenNotATerminal(t *testing.T) {
	w := &buf{}
	stop := start(w, "Searching chats", false)
	time.Sleep(450 * time.Millisecond)
	stop()
	if w.String() != "" {
		t.Fatalf("wrote %q to a non-terminal", w.String())
	}
}

func TestAnimatesSlowStepsAndClears(t *testing.T) {
	w := &buf{}
	stop := start(w, "Searching chats", true)
	time.Sleep(650 * time.Millisecond)
	stop()
	stop() // twice is fine
	out := w.String()
	if !strings.Contains(out, "Searching chats") || strings.Count(out, "\r") < 2 {
		t.Fatalf("no animation: %q", out)
	}
	if !strings.HasSuffix(out, "\r\x1b[K") {
		t.Fatalf("line not cleared at the end: %q", out)
	}
}

func TestQuickStepsShowNothing(t *testing.T) {
	w := &buf{}
	stop := start(w, "Fast", true)
	time.Sleep(50 * time.Millisecond)
	stop()
	if w.String() != "" {
		t.Fatalf("flickered for a quick step: %q", w.String())
	}
}
