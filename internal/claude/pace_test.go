package claude

import (
	"strings"
	"testing"
	"time"
)

func TestPredictUsagePace(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	points := []Point{
		{T: now.Add(-30 * time.Minute).UnixMilli(), Five: 50, Seven: 10},
		{T: now.Add(-20 * time.Minute).UnixMilli(), Five: 55, Seven: 11},
		{T: now.Add(-10 * time.Minute).UnixMilli(), Five: 60, Seven: 12},
	}
	pace, ok := Predict(points, "5h", floatPtr(60), 0, now)
	if !ok || pace.PerHour != 30 || pace.ToLimit != 80*time.Minute {
		t.Fatalf("pace = %+v, ok=%v", pace, ok)
	}
	if got := PaceText(pace); !strings.Contains(got, "at 30.0%/h") || !strings.Contains(got, "limit in 1h 20m") {
		t.Fatalf("text = %q", got)
	}
}

func TestPredictRejectsUnusableTrend(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	for name, points := range map[string][]Point{
		"one point": {{T: now.UnixMilli(), Five: 40}},
		"flat":      {{T: now.Add(-20 * time.Minute).UnixMilli(), Five: 40}, {T: now.UnixMilli(), Five: 40}},
		"falling":   {{T: now.Add(-20 * time.Minute).UnixMilli(), Five: 50}, {T: now.UnixMilli(), Five: 40}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, ok := Predict(points, "5h", floatPtr(40), 0, now); ok {
				t.Fatal("predicted from unusable history")
			}
		})
	}
}

func TestBudgetWithHistoryIncludesPace(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	s := Snapshot{FiveHour: &Window{UsedPercentage: floatPtr(60), ResetsAt: float64(now.Add(2 * time.Hour).Unix())}}
	history := []Point{{T: now.Add(-20 * time.Minute).UnixMilli(), Five: 50}, {T: now.Add(-10 * time.Minute).UnixMilli(), Five: 55}}
	got := BudgetWithHistory("work", s, history, true, now, false)
	if !strings.Contains(got, "at 30.0%/h") || !strings.Contains(got, "limit in 1h 20m") {
		t.Fatalf("budget = %q", got)
	}
}

func floatPtr(v float64) *float64 { return &v }

func TestPredictIgnoresPreviousWindow(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	resets := float64(now.Add(4 * time.Hour).Unix()) // this 5h window began 1h ago
	points := []Point{
		{T: now.Add(-90 * time.Minute).UnixMilli(), Five: 10}, // previous window
		{T: now.Add(-30 * time.Minute).UnixMilli(), Five: 20},
		{T: now.Add(-10 * time.Minute).UnixMilli(), Five: 40},
	}
	pace, ok := Predict(points, "5h", floatPtr(40), resets, now)
	if !ok || pace.PerHour != 60 {
		t.Fatalf("pace = %+v, ok=%v; want 60%%/h from this window only", pace, ok)
	}
}

func TestPredictQuietWhenResetComesFirst(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	points := []Point{{T: now.Add(-30 * time.Minute).UnixMilli(), Five: 50}, {T: now.Add(-10 * time.Minute).UnixMilli(), Five: 60}}
	if p, ok := Predict(points, "5h", floatPtr(60), float64(now.Add(30*time.Minute).Unix()), now); ok {
		t.Fatalf("limit in %s is after the reset in 30m; nothing to warn about", p.ToLimit)
	}
}

func TestPredictEdgeCases(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	at := func(min int, v float64) Point {
		return Point{T: now.Add(time.Duration(min) * time.Minute).UnixMilli(), Five: v}
	}
	// unknown reset time: only the samples after the last drop count (0, 10, 20 -> 60%/h)
	if p, ok := Predict([]Point{at(-40, 10), at(-30, 50), at(-20, 0), at(-10, 10), at(0, 20)}, "5h", floatPtr(20), 0, now); !ok || p.PerHour != 60 {
		t.Errorf("unknown reset: %+v %v", p, ok)
	}
	// newest sample already at 100%: no forecast from older samples
	if p, ok := Predict([]Point{at(-20, 70), at(-10, 80), at(0, 100)}, "5h", floatPtr(100), 0, now); ok {
		t.Errorf("exhausted: %+v", p)
	}
	// the current level is newer than the history: time to limit counts from it (70% at 30%/h -> 1h)
	if p, ok := Predict([]Point{at(-30, 50), at(-20, 55), at(-10, 60)}, "5h", floatPtr(70), 0, now); !ok || p.ToLimit != time.Hour {
		t.Errorf("current level: %+v %v", p, ok)
	}
	// samples dated after now (clock stepped back) are ignored
	if p, ok := Predict([]Point{at(-30, 50), at(-10, 60), at(30, 99)}, "5h", floatPtr(60), 0, now); !ok || p.PerHour != 30 {
		t.Errorf("future sample: %+v %v", p, ok)
	}
	// unknown usage: no forecast
	if _, ok := Predict([]Point{at(-30, 50), at(-10, 60)}, "5h", nil, 0, now); ok {
		t.Error("forecast without a current usage value")
	}
}
