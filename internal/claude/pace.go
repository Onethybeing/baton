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

// Predict estimates when a usage window reaches 100%. It uses at most the last six points of
// the current window (resetsAt in Unix seconds, 0 = unknown) and refuses to predict from a
// falling or nearly flat series, or when the window resets before the limit is reached.
func Predict(points []Point, window string, resetsAt float64, now time.Time) (Pace, bool) {
	if len(points) < 2 {
		return Pace{}, false
	}
	valid := make([]Point, 0, len(points))
	for _, p := range points {
		v := p.Five
		if window == "7d" {
			v = p.Seven
		}
		if p.T > 0 && v >= 0 && v < 100 && (resetsAt == 0 || p.T >= windowStart(window, resetsAt)) {
			valid = append(valid, p)
		}
	}
	if len(valid) < 2 {
		return Pace{}, false
	}
	sort.Slice(valid, func(i, j int) bool { return valid[i].T < valid[j].T })
	if len(valid) > 6 {
		valid = valid[len(valid)-6:]
	}
	first, last := valid[0], valid[len(valid)-1]
	firstValue, lastValue := first.Five, last.Five
	if window == "7d" {
		firstValue, lastValue = first.Seven, last.Seven
	}
	span := time.Duration(last.T-first.T) * time.Millisecond
	if span < 10*time.Minute || lastValue-firstValue < 0.5 {
		return Pace{}, false
	}
	rate := (lastValue - firstValue) / span.Hours()
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return Pace{}, false
	}
	toLimit := time.Duration((100 - lastValue) / rate * float64(time.Hour))
	if toLimit <= 0 || last.T > now.UnixMilli()+int64(24*time.Hour/time.Millisecond) {
		return Pace{}, false
	}
	if resetsAt > 0 && now.Add(toLimit).Unix() >= int64(resetsAt) {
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
