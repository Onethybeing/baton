// Package nocolor honours NO_COLOR (https://no-color.org): when it is set to anything non-empty,
// Writer removes colour codes from baton's output. Bold, dim and reverse stay, so menus still
// show the selected row; cursor moves and window titles are untouched.
package nocolor

import (
	"io"
	"os"
	"strconv"
	"strings"
)

// Enabled reports whether NO_COLOR asks for no colour.
func Enabled() bool { return os.Getenv("NO_COLOR") != "" }

// Writer returns w unchanged, or a writer that drops colour codes when NO_COLOR is set.
func Writer(w io.Writer) io.Writer {
	if !Enabled() {
		return w
	}
	if f, ok := w.(*os.File); ok {
		return fileStripper{strip(f), f}
	}
	return strip(w)
}

// fileStripper keeps the terminal handle visible, so Bubble Tea can still read the window size.
type fileStripper struct {
	*stripper
	f *os.File
}

func (fs fileStripper) Fd() uintptr                { return fs.f.Fd() }
func (fs fileStripper) Read(p []byte) (int, error) { return fs.f.Read(p) }
func (fs fileStripper) Close() error               { return nil }

type stripper struct {
	w       io.Writer
	pending []byte // an escape sequence cut off at the end of the last Write
}

func strip(w io.Writer) *stripper { return &stripper{w: w} }

func (s *stripper) Write(p []byte) (int, error) {
	buf := append(s.pending, p...)
	s.pending = nil
	var out []byte
	for i := 0; i < len(buf); {
		if buf[i] != 0x1b {
			out = append(out, buf[i])
			i++
			continue
		}
		if i+1 >= len(buf) { // lone ESC at the end: wait for the rest
			s.pending = append([]byte{}, buf[i:]...)
			break
		}
		if buf[i+1] != '[' { // not CSI (e.g. OSC title): pass through
			out = append(out, buf[i])
			i++
			continue
		}
		j := i + 2
		for j < len(buf) && (buf[j] >= '0' && buf[j] <= '9' || buf[j] == ';' || buf[j] == ':') {
			j++
		}
		if j >= len(buf) {
			s.pending = append([]byte{}, buf[i:]...)
			break
		}
		if buf[j] == 'm' {
			if kept := keep(string(buf[i+2 : j])); kept != "" {
				out = append(out, "\x1b["+kept+"m"...)
			}
		} else {
			out = append(out, buf[i:j+1]...)
		}
		i = j + 1
	}
	if _, err := s.w.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

// keep returns the SGR parameters that are not colours ("" when none are left).
func keep(params string) string {
	if params == "" {
		return "0"
	}
	parts := strings.Split(params, ";")
	var out []string
	for i := 0; i < len(parts); i++ {
		head, sub, _ := strings.Cut(parts[i], ":") // 38:5:208 carries its colour in sub-parameters
		n, _ := strconv.Atoi(head)
		switch {
		case parts[i] == "": // an empty parameter means reset
			out = append(out, "0")
		case sub != "" && (n == 38 || n == 48 || n == 58):
		case n == 38 || n == 48 || n == 58: // extended colour: 5;n or 2;r;g;b follow
			if i+1 < len(parts) && parts[i+1] == "5" {
				i += 2
			} else if i+1 < len(parts) && parts[i+1] == "2" {
				i += 4
			}
		case sub == "" && (n >= 30 && n <= 49 || n >= 90 && n <= 107):
		default:
			out = append(out, parts[i])
		}
	}
	return strings.Join(out, ";")
}
