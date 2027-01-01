package statusline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/paths"
)

func setup(t *testing.T) (paths.Paths, string) {
	uh := t.TempDir()
	p := paths.Paths{BatonHome: filepath.Join(uh, ".baton"), UserHome: uh, ClaudeMain: filepath.Join(uh, ".claude")}
	work := filepath.Join(uh, ".claude-work")
	accounts.Save(p, []accounts.Account{{Name: "main", Agent: "claude"}, {Name: "work", Dir: work, Agent: "claude"}})
	return p, work
}

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func runSL(t *testing.T, p paths.Paths, payload string, e map[string]string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run(p, []byte(payload), env(e), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestTagAndRunsFile(t *testing.T) {
	p, work := setup(t)
	got := runSL(t, p, `{"session_id":"abc-1","model":{"display_name":"Opus"}}`, map[string]string{"CLAUDE_CONFIG_DIR": work, "BATON_RUN_ID": "r1", "NO_COLOR": "1"})
	if got != "● work | Opus" {
		t.Fatalf("got %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(p.BatonHome, "runs", "r1.txt")); string(b) != "abc-1" {
		t.Fatalf("runs file %q", b)
	}
	colored := runSL(t, p, `{}`, map[string]string{})
	if colored != "\x1b[1;34m● main\x1b[0m \x1b[2m|\x1b[0m " {
		t.Fatalf("colored %q", colored)
	}
}

func TestMainNamedExplicitly(t *testing.T) {
	p, _ := setup(t)
	got := runSL(t, p, `{"model":{"display_name":"Opus"}}`, map[string]string{"CLAUDE_CONFIG_DIR": p.ClaudeMain, "NO_COLOR": "1"})
	if got != "● main | Opus" {
		t.Fatalf("CLAUDE_CONFIG_DIR=~/.claude is the main account, got %q", got)
	}
}

func TestBadRunIDNotWritten(t *testing.T) {
	p, _ := setup(t)
	runSL(t, p, `{"session_id":"../../x"}`, map[string]string{"BATON_RUN_ID": "r1", "NO_COLOR": "1"})
	if _, err := os.Stat(filepath.Join(p.BatonHome, "runs", "r1.txt")); err == nil {
		t.Fatal("unsafe session id written")
	}
}

func TestSnapshotKnownOnly(t *testing.T) {
	p, work := setup(t)
	rl := `{"rate_limits":{"five_hour":{"used_percentage":12,"resets_at":1999999999,"extra":true}}}`
	if got := runSL(t, p, rl, map[string]string{"CLAUDE_CONFIG_DIR": filepath.Join(p.UserHome, ".claude-zed"), "NO_COLOR": "1"}); got != "● zed | " {
		t.Fatalf("unknown account tag %q", got)
	}
	if m, _ := filepath.Glob(filepath.Join(p.BatonHome, "usage", "*.json")); len(m) != 0 {
		t.Fatalf("snapshot saved for an unknown account: %v", m)
	}
	runSL(t, p, rl, map[string]string{"CLAUDE_CONFIG_DIR": work, "NO_COLOR": "1"})
	b, _ := os.ReadFile(filepath.Join(p.BatonHome, "usage", "work.json"))
	var s map[string]json.RawMessage
	if json.Unmarshal(b, &s) != nil || !strings.Contains(string(s["five_hour"]), `"extra":true`) || s["updatedAt"] == nil {
		t.Fatalf("snapshot %s", b)
	}
}

func TestWarningIsPlain(t *testing.T) {
	p, _ := setup(t)
	os.MkdirAll(filepath.Join(p.BatonHome, "usage"), 0o755)
	os.WriteFile(filepath.Join(p.BatonHome, "usage", "b.json"), []byte(`{"five_hour":{"used_percentage":30}}`), 0o644)
	reset := time.Now().Add(80*time.Minute + 20*time.Second).Unix()
	got := runSL(t, p, fmt.Sprintf(`{"rate_limits":{"five_hour":{"used_percentage":95.4,"resets_at":%d}}}`, reset), map[string]string{"NO_COLOR": "1"})
	if got != "● main |  | ⚠ 95% used · resets in 1h 20m" {
		t.Fatalf("got %q (no account suggestion, just usage and reset)", got)
	}
	if got := runSL(t, p, `{"rate_limits":{"five_hour":{"used_percentage":50}}}`, map[string]string{"NO_COLOR": "1", "BATON_WARN": "40"}); got != "● main |  | ⚠ 50% used" {
		t.Fatalf("BATON_WARN / no reset time: %q", got)
	}
}

func TestWarningIncludesPaceFromHistory(t *testing.T) {
	p, work := setup(t)
	now := time.Now()
	history := fmt.Sprintf(`{"t":%d,"f":70,"s":-1}
{"t":%d,"f":75,"s":-1}
`, now.Add(-20*time.Minute).UnixMilli(), now.Add(-10*time.Minute).UnixMilli())
	os.MkdirAll(filepath.Join(p.BatonHome, "usage"), 0o755)
	if err := os.WriteFile(filepath.Join(p.BatonHome, "usage", "work.history.jsonl"), []byte(history), 0o644); err != nil {
		t.Fatal(err)
	}
	reset := now.Add(time.Hour).Unix()
	got := runSL(t, p, fmt.Sprintf(`{"rate_limits":{"five_hour":{"used_percentage":80,"resets_at":%d}}}`, reset), map[string]string{"CLAUDE_CONFIG_DIR": work, "NO_COLOR": "1", "BATON_WARN": "70"})
	if !strings.Contains(got, "5h at 30.0%/h") || !strings.Contains(got, "limit in 40m") {
		t.Fatalf("pace warning = %q", got)
	}
}

func TestInnerCommandAndTimeout(t *testing.T) {
	p, _ := setup(t)
	os.WriteFile(filepath.Join(p.BatonHome, "statusline-inner.txt"), []byte("read x; echo \"got:$x\"\n"), 0o644)
	if got := runSL(t, p, `{"a":1}`, map[string]string{"NO_COLOR": "1"}); got != `● main | got:{"a":1}` {
		t.Fatalf("inner output %q", got)
	}
	os.WriteFile(filepath.Join(p.BatonHome, "statusline-inner.txt"), []byte("sleep 10"), 0o644)
	old := InnerTimeout
	InnerTimeout = 300 * time.Millisecond
	defer func() { InnerTimeout = old }()
	start := time.Now()
	got := runSL(t, p, `{}`, map[string]string{"NO_COLOR": "1"})
	if time.Since(start) > 5*time.Second || got != "● main | " {
		t.Fatalf("timeout not applied: %q after %v", got, time.Since(start))
	}
}

func TestParallelRuns(t *testing.T) {
	p, work := setup(t)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out bytes.Buffer
			Run(p, []byte(`{"rate_limits":{"five_hour":{"used_percentage":5}}}`), env(map[string]string{"CLAUDE_CONFIG_DIR": work, "NO_COLOR": "1"}), &out)
		}()
	}
	wg.Wait()
	b, _ := os.ReadFile(filepath.Join(p.BatonHome, "usage", "work.json"))
	var s map[string]any
	if json.Unmarshal(b, &s) != nil {
		t.Fatalf("snapshot damaged: %s", b)
	}
	acc, _ := os.ReadFile(filepath.Join(p.BatonHome, "accounts.json"))
	if !strings.Contains(string(acc), `"work"`) {
		t.Fatal("accounts.json changed")
	}
}

func TestStatuslineRecordsHistory(t *testing.T) {
	p, work := setup(t)
	runSL(t, p, `{"rate_limits":{"five_hour":{"used_percentage":33},"seven_day":{"used_percentage":12}}}`, map[string]string{"CLAUDE_CONFIG_DIR": work, "NO_COLOR": "1"})
	b, err := os.ReadFile(filepath.Join(p.BatonHome, "usage", "work.history.jsonl"))
	if err != nil || !strings.Contains(string(b), `"f":33`) || !strings.Contains(string(b), `"s":12`) {
		t.Fatalf("history not recorded: %q %v", b, err)
	}
}

func TestContextWindowTag(t *testing.T) {
	p, _ := setup(t)
	for _, tc := range []struct{ name, context, tag string }{
		{"unavailable", "null", ""},
		{"no percentage", "{}", ""},
		{"not numeric", `{"used_percentage":"unknown"}`, ""},
		{"no API response", `{"used_percentage":null}`, ""},
		{"zero", `{"used_percentage":0}`, " · context 0%"},
		{"below threshold", `{"used_percentage":79.4}`, " · context 79%"},
		{"fraction", `{"used_percentage":42.666}`, " · context 43%"},
		{"rounds up to threshold", `{"used_percentage":79.6}`, " · context 80% · /note or hand off before compaction"},
		{"at threshold", `{"used_percentage":80}`, " · context 80% · /note or hand off before compaction"},
		{"full", `{"used_percentage":100}`, " · context 100% · /note or hand off before compaction"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := `{"model":{"display_name":"Opus"},"context_window":` + tc.context + `}`
			got := runSL(t, p, input, map[string]string{"NO_COLOR": "1"})
			if want := "● main" + tc.tag + " | Opus"; got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}
