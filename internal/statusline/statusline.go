// Package statusline is Claude Code's status line command: it prefixes the active account's name to
// the user's own status line, tells the launcher which chat is running, saves usage snapshots for
// /usage-all, and warns near the limit. Same output as the old statusline.js.
package statusline

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

var (
	colors  = []string{"34", "35", "33", "32", "36"} // blue, magenta, yellow, green, cyan
	reSafe  = regexp.MustCompile(`^[\w-]+$`)
	reClaud = regexp.MustCompile(`^\.claude-?`)
	reWord  = regexp.MustCompile(`[^A-Za-z0-9_-]`)
)

type window struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       float64  `json:"resets_at"`
}

type payload struct {
	SessionID string `json:"session_id"`
	Model     struct {
		DisplayName string `json:"display_name"`
	} `json:"model"`
	RateLimits struct {
		FiveHour json.RawMessage `json:"five_hour"`
		SevenDay json.RawMessage `json:"seven_day"`
	} `json:"rate_limits"`
}

func normLower(d string) string {
	if d == "" {
		return ""
	}
	return strings.ToLower(accounts.Norm(d))
}

func accountInfo(p paths.Paths, configDir string) (name, color string, known bool) {
	dir := normLower(configDir)
	for i, a := range accounts.Raw(p) {
		if normLower(a.Dir) == dir {
			return a.Name, colors[i%len(colors)], true
		}
	}
	if dir == "" {
		return "default", "37", false
	}
	n := reClaud.ReplaceAllString(filepath.Base(dir), "")
	if n == "" {
		n = "default"
	}
	return n, "37", false
}

func parseWindow(raw json.RawMessage) *window {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var w window
	if json.Unmarshal(raw, &w) != nil {
		return nil
	}
	return &w
}

func jsRound(x float64) int64 { return int64(math.Floor(x + 0.5)) }

// Run reads Claude Code's status JSON (in) and writes the status line to out.
func Run(p paths.Paths, in []byte, getenv func(string) string, out io.Writer) error {
	var pl payload
	json.Unmarshal(in, &pl)
	name, color, known := accountInfo(p, getenv("CLAUDE_CONFIG_DIR"))

	// Tell the launcher which chat this run is in (exact id, also after /resume inside Claude).
	if run := getenv("BATON_RUN_ID"); run != "" && reSafe.MatchString(run) && reSafe.MatchString(pl.SessionID) {
		fsx.WriteAtomic(filepath.Join(p.BatonHome, "runs", run+".txt"), []byte(pl.SessionID))
	}
	five, seven := parseWindow(pl.RateLimits.FiveHour), parseWindow(pl.RateLimits.SevenDay)
	// Save this account's usage for /usage-all (never fails the status line).
	if known && (five != nil || seven != nil) {
		snap := struct {
			UpdatedAt int64           `json:"updatedAt"`
			FiveHour  json.RawMessage `json:"five_hour,omitempty"`
			SevenDay  json.RawMessage `json:"seven_day,omitempty"`
		}{time.Now().UnixMilli(), nil, nil}
		if five != nil {
			snap.FiveHour = pl.RateLimits.FiveHour
		}
		if seven != nil {
			snap.SevenDay = pl.RateLimits.SevenDay
		}
		if b, err := json.Marshal(snap); err == nil {
			fsx.WriteAtomic(filepath.Join(p.BatonHome, "usage", reWord.ReplaceAllString(name, "_")+".json"), b)
		}
		// usage history for `baton usage --history` (appends at most every 10 minutes)
		var f5, f7 *float64
		if five != nil {
			f5 = five.UsedPercentage
		}
		if seven != nil {
			f7 = seven.UsedPercentage
		}
		claude.AppendHistory(p, name, f5, f7, time.Now())
	}

	noColor := getenv("NO_COLOR") != "" || getenv("FORCE_COLOR") == "0"
	label := "● " + name
	prefix := fmt.Sprintf("\x1b[1;%sm%s\x1b[0m \x1b[2m|\x1b[0m ", color, label)
	if noColor {
		prefix = label + " | "
	}

	inner := ""
	if b, err := fsx.ReadFile(filepath.Join(p.BatonHome, "statusline-inner.txt")); err == nil && strings.TrimSpace(string(b)) != "" {
		inner = runInner(strings.TrimSpace(string(b)), in)
	} else {
		inner = pl.Model.DisplayName
	}
	lines := strings.Split(strings.TrimRight(inner, "\n"), "\n")
	lines[0] = prefix + lines[0]

	if seg, used, ok := warning(p, name, five, seven, getenv("BATON_WARN")); ok {
		if noColor {
			lines[len(lines)-1] += " | " + seg
		} else {
			c := 33
			if used >= 98 {
				c = 31
			}
			lines[len(lines)-1] += fmt.Sprintf(" \x1b[2m|\x1b[0m \x1b[1;%dm%s\x1b[0m", c, seg)
		}
	}
	_, err := io.WriteString(out, strings.Join(lines, "\n"))
	return err
}

func free(w *window, now time.Time) float64 {
	if w == nil || w.UsedPercentage == nil {
		return 100
	}
	if w.ResetsAt != 0 && w.ResetsAt*1000 <= float64(now.UnixMilli()) {
		return 100
	}
	return 100 - *w.UsedPercentage
}

// warning: at BATON_WARN % (default 90) suggest the account with the most room left.
func warning(p paths.Paths, name string, five, seven *window, warnEnv string) (string, float64, bool) {
	used := 0.0
	for _, w := range []*window{five, seven} {
		if w != nil && w.UsedPercentage != nil && *w.UsedPercentage > used {
			used = *w.UsedPercentage
		}
	}
	warnAt, err := strconv.ParseFloat(strings.TrimSpace(warnEnv), 64)
	if err != nil || warnAt == 0 {
		warnAt = 90
	}
	if used < warnAt {
		return "", used, false
	}
	now := time.Now()
	own := reWord.ReplaceAllString(name, "_")
	bestName, bestRoom, found := "", int64(0), false
	dir := filepath.Join(p.BatonHome, "usage")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		other := strings.TrimSuffix(e.Name(), ".json")
		if !strings.HasSuffix(e.Name(), ".json") || other == own {
			continue
		}
		b, err := fsx.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var s struct {
			FiveHour *window `json:"five_hour"`
			SevenDay *window `json:"seven_day"`
		}
		if json.Unmarshal(b, &s) != nil {
			continue
		}
		room := jsRound(math.Min(free(s.FiveHour, now), free(s.SevenDay, now)))
		if !found || room > bestRoom {
			bestName, bestRoom, found = other, room, true
		}
	}
	tip := "switch account? (/exit, S)"
	if found {
		tip = fmt.Sprintf("switch? %s %d%% free", bestName, bestRoom)
	}
	return fmt.Sprintf("⚠ %d%% · %s", jsRound(used), tip), used, true
}
