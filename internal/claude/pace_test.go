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
	pace, ok := Predict(points, "5h", 0, now)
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
			if _, ok := Predict(points, "5h", 0, now); ok {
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
	if !strings.Contains(got, "at 30.0%/h") || !strings.Contains(got, "limit in 1h 30m") {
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
	pace, ok := Predict(points, "5h", resets, now)
	if !ok || pace.PerHour != 60 {
		t.Fatalf("pace = %+v, ok=%v; want 60%%/h from this window only", pace, ok)
	}
}

func TestPredictQuietWhenResetComesFirst(t *testing.T) {
	now := time.UnixMilli(1_700_000_000_000)
	points := []Point{{T: now.Add(-30 * time.Minute).UnixMilli(), Five: 50}, {T: now.Add(-10 * time.Minute).UnixMilli(), Five: 60}}
	if p, ok := Predict(points, "5h", float64(now.Add(30*time.Minute).Unix()), now); ok {
		t.Fatalf("limit in %s is after the reset in 30m; nothing to warn about", p.ToLimit)
	}
}
