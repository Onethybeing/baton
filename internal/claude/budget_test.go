package claude

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
)

func win(used float64, resetIn time.Duration, now time.Time) *Window {
	return &Window{UsedPercentage: &used, ResetsAt: float64(now.Add(resetIn).Unix())}
}

func TestBudgetLevels(t *testing.T) {
	now := time.Now()
	s := Snapshot{FiveHour: win(30, time.Hour, now), SevenDay: win(20, 48*time.Hour, now), UpdatedAt: now.UnixMilli()}
	if got := Budget("work", s, true, now, true); got != "" {
		t.Fatalf("below 50%% the hook stays quiet, got %q", got)
	}
	if got := Budget("work", s, true, now, false); !strings.Contains(got, "5h 30% used") || !strings.Contains(got, "7d 20% used") {
		t.Fatalf("manual view: %q", got)
	}
	s.FiveHour = win(62, 110*time.Minute, now)
	got := Budget("work", s, true, now, true)
	if !strings.Contains(got, "5h 62% used, resets in 1h 50m") || strings.Contains(got, "finish") {
		t.Fatalf("62%%: one line, no advice: %q", got)
	}
	s.FiveHour = win(85, 40*time.Minute, now)
	got = Budget("work", s, true, now, true)
	if !strings.Contains(got, "85%") || !strings.Contains(got, "finish") || strings.Contains(strings.ToLower(got), "switch") {
		t.Fatalf("85%%: advice to finish cleanly, never to switch accounts: %q", got)
	}
	s.FiveHour = win(99, -time.Minute, now) // that window already reset
	if got := Budget("work", s, true, now, true); got != "" {
		t.Fatalf("a reset window counts as free: %q", got)
	}
	if got := Budget("work", Snapshot{}, false, now, true); got != "" {
		t.Fatalf("no data: hook quiet, got %q", got)
	}
	if got := Budget("work", Snapshot{}, false, now, false); !strings.Contains(got, "no usage data") {
		t.Fatalf("no data, manual: %q", got)
	}
}

func TestUsageMarksMainWhenNamedExplicitly(t *testing.T) {
	p := tp(t)
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "work", Dir: filepath.Join(p.UserHome, ".claude-work"), Agent: "claude"}})
	if !strings.Contains(UsageTable(p, p.ClaudeMain, time.Now()), "* main") {
		t.Fatal("CLAUDE_CONFIG_DIR=~/.claude should mark main as current")
	}
	if rows, _ := UsageList(p, p.ClaudeMain); !rows[0].Current {
		t.Fatalf("UsageList: %+v", rows)
	}
}
