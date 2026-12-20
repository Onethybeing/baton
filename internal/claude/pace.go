package claude

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// Pace is a linear estimate from recent usage history. It is informational only.
type Pace struct {
	PerHour float64
	ToLimit time.Duration
}

// Predict estimates when a usage window reaches 100%. used is the current level (nil = unknown:
// no forecast); resetsAt is in Unix seconds (0 = unknown). Only samples of the current window
// count: those after its start, or after the last drop when the reset time is unknown. It stays
// silent for a flat, falling or exhausted series, and when the window resets before the limit.
func Predict(points []Point, window string, used *float64, resetsAt float64, now time.Time) (Pace, bool) {
	nowMs := now.UnixMilli()
	if used == nil || *used >= 100 || (resetsAt > 0 && int64(resetsAt*1000) <= nowMs) {
		return Pace{}, false
	}
	type sample struct {
		t int64
		v float64
	}
	var xs []sample
	for _, p := range points {
		v := p.Five
		if window == "7d" {
			v = p.Seven
		}
		if p.T > 0 && p.T <= nowMs && v >= 0 && (resetsAt == 0 || p.T >= windowStart(window, resetsAt)) {
			xs = append(xs, sample{p.T, v})
		}
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i].t < xs[j].t })
	for i := len(xs) - 1; i > 0; i-- {
		if xs[i].v < xs[i-1].v { // a reset we could not date: keep only what follows it
			xs = xs[i:]
			break
		}
	}
	if len(xs) > 6 {
		xs = xs[len(xs)-6:]
	}
	if len(xs) < 2 || xs[len(xs)-1].v >= 100 {
		return Pace{}, false
	}
	first, last := xs[0], xs[len(xs)-1]
	span := time.Duration(last.t-first.t) * time.Millisecond
	if span < 10*time.Minute || last.v-first.v < 0.5 {
		return Pace{}, false
	}
	rate := (last.v - first.v) / span.Hours()
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return Pace{}, false
	}
	toLimit := time.Duration((100 - max(*used, last.v)) / rate * float64(time.Hour))
	if toLimit <= 0 || (resetsAt > 0 && now.Add(toLimit).Unix() >= int64(resetsAt)) {
		return Pace{}, false // the window resets first: no limit to warn about
	}
	return Pace{PerHour: rate, ToLimit: toLimit}, true
}

// windowStart: when the window ending at resetsAt (Unix seconds) began, in Unix milliseconds.
func windowStart(window string, resetsAt float64) int64 {
	length := 5 * time.Hour
	if window == "7d" {
		length = 7 * 24 * time.Hour
	}
	return int64(resetsAt*1000) - length.Milliseconds()
}

// PaceText formats a forecast for the budget, table, and status line.
func PaceText(p Pace) string {
	return fmt.Sprintf("at %.1f%%/h, limit in %s", p.PerHour, durationText(p.ToLimit))
}

func durationText(d time.Duration) string {
	minutes := int(math.Round(d.Minutes()))
	if minutes < 1 {
		return "<1m"
	}
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	hours := minutes / 60
	if hours < 24 {
		return fmt.Sprintf("%dh %dm", hours, minutes%60)
	}
	return fmt.Sprintf("%dd %dh", hours/24, hours%24)
}
