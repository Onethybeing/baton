// Package mascot draws baton's relay runner: a start screen (the "baton" logo with a runner
// sprinting under it) and the handoff when you pass the baton to another account. Plain ASCII and
// 256-colour codes only; it plays only on a terminal at least Width+2 columns wide, never in
// scripts or windows too short for the scene, and BATON_NO_ANIMATION=1 turns it off (NO_COLOR removes the colours, see nocolor).
package mascot

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Onethybeing/baton/internal/nocolor"
)

// Width of every frame.
const Width = 60

// xterm-256 colours
const (
	cDefault = 0
	cAmber   = 215
	cCyan    = 80
	cPink    = 205
	cDim     = 240
	cText    = 252
)

// logo: "baton" in FIGlet's slant font (FIGlet fonts: BSD-3-Clause, (C) Glenn Chappell, Ian Chai,
// John Cowan, Christiaan Keet).
var logo = []string{
	"    __             __",
	"   / /_   ____ _  / /_  ____    ____",
	"  / __ \\ / __ `/ / __/ / __ \\  / __ \\",
	" / /_/ // /_/ / / /_  / /_/ / / / / /",
	"/_.___/ \\__,_/  \\__/  \\____/ /_/ /_/",
}

var gradient = []int{80, 75, 69, 105, 141, 177, 170, 205} // cyan to pink, left to right

var (
	run = [2][]string{
		{"  o  ", " /|\\=", " / \\ "},
		{"  o  ", " _|\\=", "  |\\ "},
	}
	wait = []string{"  o  ", "_/|\\ ", " / > "}
	wave = []string{" \\o/ ", "  |  ", " / \\ "}
)

type cell struct {
	ch   byte
	col  int
	bold bool
}

type frame [][]cell

func newFrame(h int) frame {
	f := make(frame, h)
	for y := range f {
		f[y] = make([]cell, Width)
		for x := range f[y] {
			f[y][x] = cell{' ', cDefault, false}
		}
	}
	return f
}

// put draws s at x,y; spaces are see-through and '=' is the baton.
func (f frame) put(x, y int, s string, col int) {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c != ' ' && x+i >= 0 && x+i < Width && y >= 0 && y < len(f) {
			if c == '=' {
				f[y][x+i] = cell{c, cPink, true}
			} else {
				f[y][x+i] = cell{c, col, false}
			}
		}
	}
}

func (f frame) text(x, y int, parts ...any) { // pairs of (string, colour)
	for i := 0; i+1 < len(parts); i += 2 {
		s, col := parts[i].(string), parts[i+1].(int)
		for j := 0; j < len(s); j++ {
			if x+j < Width {
				f[y][x+j] = cell{s[j], col, false}
			}
		}
		x += len(s)
	}
}

func (f frame) ground(y int) { f.put(2, y, strings.Repeat("_", Width-4), cDim) }

func (f frame) runner(x, y int, sprite []string, col int, speed bool) {
	for i, row := range sprite {
		f.put(x, y+i, row, col)
	}
	if speed && x >= 4 {
		f.put(x-4, y+1, "- -", cDim)
		f.put(x-3, y+2, "-", cDim)
	}
}

func (f frame) logo(reveal int) {
	for y, row := range logo {
		for x := 0; x < len(row) && x < reveal; x++ {
			if row[x] != ' ' {
				f[y][x+4] = cell{row[x], gradient[min(len(gradient)-1, x*len(gradient)/37)], true}
			}
		}
	}
}

func (f frame) lines() []string {
	out := make([]string, len(f))
	for y, row := range f {
		var b strings.Builder
		end := len(row)
		for end > 0 && row[end-1].ch == ' ' {
			end--
		}
		cur, bold := -1, false
		for x := 0; x < end; x++ {
			c := row[x]
			if c.ch != ' ' && (c.col != cur || c.bold != bold) {
				switch {
				case c.col == cDefault:
					b.WriteString("\x1b[0m")
				case c.bold:
					fmt.Fprintf(&b, "\x1b[0;1;38;5;%dm", c.col)
				default:
					fmt.Fprintf(&b, "\x1b[0;38;5;%dm", c.col)
				}
				cur, bold = c.col, c.bold
			}
			b.WriteByte(c.ch)
		}
		if cur != -1 {
			b.WriteString("\x1b[0m")
		}
		out[y] = b.String()
	}
	return out
}

type scene struct {
	frames [][]string
	delays []time.Duration
}

func (s *scene) add(f frame, d time.Duration) {
	s.frames = append(s.frames, f.lines())
	s.delays = append(s.delays, d)
}

// splashFrames: the logo wipes in, a runner sprints under it, then the tagline.
func splashFrames(version string) [][]string { return splash(version).frames }

func splash(version string) *scene {
	s := &scene{}
	const h, groundY = 12, 9
	for r := 0; r < 42; r += 6 {
		f := newFrame(h)
		f.logo(r)
		s.add(f, 30*time.Millisecond)
	}
	for i, x := 0, 0; x < Width-6; i, x = i+1, x+4 {
		f := newFrame(h)
		f.logo(99)
		f.ground(groundY)
		f.runner(x, 6, run[i%2], cAmber, true)
		s.add(f, 30*time.Millisecond)
	}
	f := newFrame(h)
	f.logo(99)
	f.ground(groundY)
	f.text(6, 11, "pass the baton", cText, "   v"+strings.TrimPrefix(version, "v"), cDim)
	s.add(f, 0)
	return s
}

// passFrames: from races in and hands the baton to to, who sprints off while from waves.
func passFrames(from, to string) [][]string { return pass(from, to).frames }

func pass(from, to string) *scene {
	s := &scene{}
	const h, groundY, meet = 6, 3, 22
	from, to = short(from), short(to)
	hands := func(f frame) { f.text(4, 5, from, cAmber, " hands the baton to ", cText, to, cCyan) }
	for i, x := 0, 2; x <= meet; i, x = i+1, x+2 {
		f := newFrame(h)
		f.ground(groundY)
		f.runner(x, 0, run[i%2], cAmber, true)
		f.runner(meet+5, 0, wait, cCyan, false)
		f.text(4, 5, from, cAmber, " is on the way...", cText)
		s.add(f, 40*time.Millisecond)
	}
	f := newFrame(h)
	f.ground(groundY)
	f.runner(meet, 0, run[0], cAmber, false)
	f.runner(meet+5, 0, wait, cCyan, false)
	hands(f)
	s.add(f, 250*time.Millisecond)
	for i, x := 0, meet+5; x < Width-5; i, x = i+1, x+3 {
		f := newFrame(h)
		f.ground(groundY)
		f.runner(meet, 0, wave, cAmber, false)
		f.runner(x, 0, run[i%2], cCyan, true)
		hands(f)
		s.add(f, 40*time.Millisecond)
	}
	f = newFrame(h)
	f.ground(groundY)
	f.runner(meet, 0, wave, cAmber, false)
	f.text(4, 5, to, cCyan, " has the baton. Same chat, carry on.", cText)
	s.add(f, 700*time.Millisecond)
	return s
}

func short(name string) string {
	if len(name) > 14 {
		return name[:13] + "."
	}
	return name
}

// play draws the frames in place (each over the last). clear: erase the drawing at the end.
func play(w io.Writer, frames [][]string, delay time.Duration, enabled, clear bool) {
	playScene(w, &scene{frames: frames, delays: repeat(delay, len(frames))}, enabled, clear)
}

func repeat(d time.Duration, n int) []time.Duration {
	out := make([]time.Duration, n)
	for i := range out {
		out[i] = d
	}
	return out
}

func playScene(w io.Writer, s *scene, enabled, clear bool) {
	if !enabled || len(s.frames) == 0 {
		return
	}
	n := len(s.frames[0])
	fmt.Fprint(w, "\x1b[?25l") // hide the cursor while drawing
	for i, f := range s.frames {
		if i > 0 {
			fmt.Fprintf(w, "\x1b[%dA", n)
		}
		for _, line := range f {
			fmt.Fprintf(w, "\r\x1b[K%s\n", line)
		}
		time.Sleep(s.delays[i])
	}
	fmt.Fprint(w, "\x1b[?25h")
	if clear {
		fmt.Fprintf(w, "\x1b[%dA\x1b[J", n)
	}
}

// fits: a scene of rows lines can be redrawn in place (a shorter window would scroll and smear it).
func fits(w, h, rows int) bool { return w >= Width+2 && h > rows }

// on: stdout is a terminal big enough for s, and the user has not turned the animation off.
func on(s *scene) bool {
	if os.Getenv("BATON_NO_ANIMATION") != "" || !term.IsTerminal(int(os.Stdout.Fd())) || len(s.frames) == 0 {
		return false
	}
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	return err == nil && fits(w, h, len(s.frames[0]))
}

// Splash shows the start screen; the logo and tagline stay above what follows.
func Splash(version string) {
	s := splash(version)
	playScene(nocolor.Writer(os.Stdout), s, on(s), false)
}

// Pass shows the handoff from one account to the next, then clears it.
func Pass(from, to string) {
	s := pass(from, to)
	playScene(nocolor.Writer(os.Stdout), s, on(s), true)
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && !(s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 'a' && s[i] <= 'z') {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
