package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// Point is one history record: time (ms) and 5h / 7d used % (-1 = unknown).
type Point struct {
	T     int64   `json:"t"`
	Five  float64 `json:"f"`
	Seven float64 `json:"s"`
}

const (
	historyEvery = 10 * time.Minute
	historyKeep  = 14 * 24 * time.Hour
)

func historyFile(p paths.Paths, name string) string {
	return filepath.Join(p.BatonHome, "usage", reNotWord.ReplaceAllString(name, "_")+".history.jsonl")
}

func val(v *float64) float64 {
	if v == nil {
		return -1
	}
	return *v
}

// edgeLine reads the first (or last) complete line of a file without reading all of it.
func edgeLine(f *os.File, last bool) []byte {
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return nil
	}
	n := min(st.Size(), 512)
	off := int64(0)
	if last {
		off = st.Size() - n
	}
	buf := make([]byte, n)
	f.ReadAt(buf, off)
	lines := bytes.Split(bytes.TrimRight(buf, "\n"), []byte("\n"))
	if last {
		return lines[len(lines)-1]
	}
	return lines[0]
}

// AppendHistory records usage for an account at most every 10 minutes (called by the status line,
// so it only appends; once a day it trims records older than 14 days).
func AppendHistory(p paths.Paths, name string, five, seven *float64, now time.Time) error {
	file := historyFile(p, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	var lastP, firstP Point
	// skip when the last record is less than 10 minutes old (a record from the future, e.g. after a
	// clock change, doesn't block new ones)
	if json.Unmarshal(edgeLine(f, true), &lastP) == nil {
		if d := now.Sub(time.UnixMilli(lastP.T)); d >= 0 && d < historyEvery {
			f.Close()
			return nil
		}
	}
	line, _ := json.Marshal(Point{now.UnixMilli(), val(five), val(seven)})
	_, err = f.Write(append(line, '\n'))
	old := json.Unmarshal(edgeLine(f, false), &firstP) == nil && now.Sub(time.UnixMilli(firstP.T)) > historyKeep+24*time.Hour
	f.Close()
	if err != nil || !old {
		return err
	}
	var keep []byte
	for _, pt := range ReadHistory(p, name) {
		if now.Sub(time.UnixMilli(pt.T)) <= historyKeep {
			b, _ := json.Marshal(pt)
			keep = append(append(keep, b...), '\n')
		}
	}
	return fsx.WriteAtomic(file, keep)
}

// ReadHistory returns an account's usage history, oldest first.
func ReadHistory(p paths.Paths, name string) []Point {
	b, err := fsx.ReadFile(historyFile(p, name))
	if err != nil {
		return nil
	}
	var out []Point
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		var pt Point
		if json.Unmarshal(sc.Bytes(), &pt) == nil {
			out = append(out, pt)
		}
	}
	return out
}

// Sparkline draws values 0-100 as blocks; a negative value (no data) is a dot.
func Sparkline(values []float64) string {
	blocks := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	for _, v := range values {
		if v < 0 {
			b.WriteRune('·')
			continue
		}
		b.WriteRune(blocks[int(math.Round(math.Min(v, 100)/100*7))])
	}
	return b.String()
}

// HistoryTable: daily peaks of the last 7 days per Claude account (`baton usage --history`).
func HistoryTable(p paths.Paths, now time.Time) string {
	list, _ := accounts.Load(p)
	var b strings.Builder
	b.WriteString("Last 7 days, daily peak (oldest left, today right; · = no data)\n\n")
	any := false
	for _, a := range list {
		if a.Agent != "claude" {
			continue
		}
		five, seven := make([]float64, 7), make([]float64, 7)
		for i := range five {
			five[i], seven[i] = -1, -1
		}
		y, m, d := now.Date()
		today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
		for _, pt := range ReadHistory(p, a.Name) {
			t := time.UnixMilli(pt.T).In(now.Location())
			day := int(today.Sub(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, now.Location())).Hours() / 24)
			if day < 0 || day > 6 {
				continue
			}
			i := 6 - day
			five[i] = math.Max(five[i], pt.Five)
			seven[i] = math.Max(seven[i], pt.Seven)
		}
		last := func(v []float64) string {
			for i := len(v) - 1; i >= 0; i-- {
				if v[i] >= 0 {
					return fmt.Sprintf("%d%%", int(math.Round(v[i])))
				}
			}
			return "-"
		}
		fmt.Fprintf(&b, "  %-14s 5h peak %s %-5s 7d %s %s\n", a.Name, Sparkline(five), last(five), Sparkline(seven), last(seven))
		any = true
	}
	if !any {
		b.WriteString("  no Claude accounts\n")
	}
	b.WriteString("\nHistory is recorded while an account is in use (every 10 minutes, kept 14 days).\n")
	return b.String()
}
