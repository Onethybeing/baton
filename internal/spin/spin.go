// Package spin shows a small animation while a slow step runs ("⠋ Searching chats…"). It writes
// to stderr only when that is a terminal, starts after 300 ms (quick steps show nothing) and clears
// its line when stopped, so output and scripts are unaffected.
package spin

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"golang.org/x/term"

	"github.com/Onethybeing/baton/internal/nocolor"
)

const delay = 300 * time.Millisecond

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Start shows msg with an animation on stderr until the returned stop is called (safe to call twice).
func Start(msg string) func() {
	return start(nocolor.Writer(os.Stderr), msg, term.IsTerminal(int(os.Stderr.Fd())) && os.Getenv("BATON_NO_SPINNER") == "")
}

func start(w io.Writer, msg string, enabled bool) func() {
	if !enabled {
		return func() {}
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-done:
			return
		case <-time.After(delay):
		}
		tick := time.NewTicker(90 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			fmt.Fprintf(w, "\r\x1b[36m%s\x1b[0m %s…", frames[i%len(frames)], msg)
			select {
			case <-done:
				fmt.Fprint(w, "\r\x1b[K")
				return
			case <-tick.C:
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			wg.Wait()
		})
	}
}
