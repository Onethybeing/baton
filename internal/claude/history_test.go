package claude

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
)

func fp(v float64) *float64 { return &v }

func TestAppendHistoryThrottle(t *testing.T) {
	p := tp(t)
	t0 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	AppendHistory(p, "main", fp(10), fp(20), t0)
	AppendHistory(p, "main", fp(11), fp(21), t0.Add(5*time.Minute))  // within 10 min: skipped
	AppendHistory(p, "main", fp(12), fp(22), t0.Add(11*time.Minute)) // recorded
	h := ReadHistory(p, "main")
	if len(h) != 2 || h[1].Five != 12 || h[1].Seven != 22 {
		t.Fatalf("got %+v", h)
	}
}

func TestHistoryTrimKeeps14Days(t *testing.T) {
	p := tp(t)
	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 20*24; i++ { // 20 days, hourly
		AppendHistory(p, "main", fp(float64(i%100)), fp(1), t0.Add(time.Duration(i)*time.Hour))
	}
	h := ReadHistory(p, "main")
	if len(h) == 0 || h[0].T < t0.Add(20*24*time.Hour-16*24*time.Hour).UnixMilli() {
		t.Fatalf("not trimmed: %d points, first %v", len(h), time.UnixMilli(h[0].T))
	}
	if st, _ := os.Stat(historyFile(p, "main")); st.Size() > 64*1024 {
		t.Fatalf("history file too big: %d", st.Size())
	}
}

func TestSparkline(t *testing.T) {
	if got := Sparkline([]float64{0, 50, 100, -1}); got != "▁▅█·" {
		t.Fatalf("got %q", got)
	}
}

func TestHistoryTable(t *testing.T) {
	p := tp(t)
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}})
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.Local)
	for d := 0; d < 3; d++ {
		day := now.AddDate(0, 0, -d)
		AppendHistory(p, "main", fp(float64(30*(d+1))), fp(float64(10*(d+1))), day.Add(-time.Hour))
	}
	got := HistoryTable(p, now)
	if !strings.Contains(got, "main") || !strings.Contains(got, "5h peak") || !strings.Contains(got, "▇▅▃ 30%") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestUsageTableMostRoom(t *testing.T) {
	p := tp(t)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "work", Dir: "W", Agent: "claude"}})
	put(t, SnapshotFile(p, "main"), `{"updatedAt":`+itoa(now.UnixMilli())+`,"five_hour":{"used_percentage":80,"resets_at":`+itoa(now.Unix()+600)+`}}`, time.Time{})
	put(t, SnapshotFile(p, "work"), `{"updatedAt":`+itoa(now.UnixMilli())+`,"five_hour":{"used_percentage":20,"resets_at":`+itoa(now.Unix()+3600)+`}}`, time.Time{})
	if got := UsageTable(p, "", now); !strings.Contains(got, "Most room now: work (5h 20% used, resets in 1h 0m; 7d unknown)") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestMostRoomIgnoresAccountsWithoutNumbers(t *testing.T) {
	p := tp(t)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "work", Dir: "W", Agent: "claude"}})
	put(t, SnapshotFile(p, "main"), `{"updatedAt":1,"five_hour":{"resets_at":1}}`, time.Time{}) // no used_percentage
	put(t, SnapshotFile(p, "work"), `{"updatedAt":1,"five_hour":{"used_percentage":20}}`, time.Time{})
	if got := UsageTable(p, "", now); !strings.Contains(got, "Most room now: work") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestMostRoomShowsSevenDay(t *testing.T) {
	p := tp(t)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}})
	put(t, SnapshotFile(p, "main"), `{"updatedAt":1,"five_hour":{"used_percentage":10},"seven_day":{"used_percentage":62.4}}`, time.Time{})
	if got := UsageTable(p, "", now); !strings.Contains(got, "Most room now: main (5h 10% used; 7d 62% used)") {
		t.Fatalf("got:\n%s", got)
	}
}
