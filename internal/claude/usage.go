package claude

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// Window is one usage window from Claude Code's status line data.
type Window struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       float64  `json:"resets_at"` // seconds; may be fractional
}

// Snapshot is what the status line saves in ~/.baton/usage/<name>.json.
type Snapshot struct {
	FiveHour  *Window `json:"five_hour,omitempty"`
	SevenDay  *Window `json:"seven_day,omitempty"`
	UpdatedAt int64   `json:"updatedAt"`
}

var reNotWord = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// SnapshotFile is the account's usage snapshot path.
func SnapshotFile(p paths.Paths, name string) string {
	return filepath.Join(p.BatonHome, "usage", reNotWord.ReplaceAllString(name, "_")+".json")
}

// ReadSnapshot reads the account's last usage snapshot.
func ReadSnapshot(p paths.Paths, name string) (Snapshot, bool) {
	var s Snapshot
	b, err := fsx.ReadFile(SnapshotFile(p, name))
	if err != nil || json.Unmarshal(b, &s) != nil {
		return Snapshot{}, false
	}
	return s, true
}

func jsRound(x float64) int64 { return int64(math.Floor(x + 0.5)) } // Math.round

func ago(ms int64) string {
	m := jsRound(float64(ms) / 60000)
	switch {
	case m < 1:
		return "just now"
	case m < 60:
		return fmt.Sprintf("%dm ago", m)
	}
	h := m / 60
	if h < 48 {
		return fmt.Sprintf("%dh %dm ago", h, m%60)
	}
	return fmt.Sprintf("%dd ago", h/24)
}

// UsageRow is one Claude account in `baton usage --json` (the raw snapshot numbers).
type UsageRow struct {
	Name      string  `json:"name"`
	Current   bool    `json:"current"`
	FiveHour  *Window `json:"five_hour"`
	SevenDay  *Window `json:"seven_day"`
	UpdatedAt int64   `json:"updated_at"` // unix ms; 0 = no data yet
}

// UsageList: the data behind UsageTable.
func UsageList(p paths.Paths, currentDir string) ([]UsageRow, error) {
	list, err := accounts.Load(p)
	if err != nil {
		return nil, err
	}
	rows := []UsageRow{}
	for _, a := range list {
		if a.Agent != "claude" {
			continue
		}
		s, _ := ReadSnapshot(p, a.Name)
		rows = append(rows, UsageRow{a.Name, sameAccountDir(p, a.Dir, currentDir), s.FiveHour, s.SevenDay, s.UpdatedAt})
	}
	return rows, nil
}

// Until formats the time left until a reset (unix seconds).
func Until(sec float64, now time.Time) string {
	m := jsRound((sec*1000 - float64(now.UnixMilli())) / 60000)
	if m < 60 {
		return fmt.Sprintf("%dm", m)
	}
	h := m / 60
	if h < 24 {
		return fmt.Sprintf("%dh %dm", h, m%60)
	}
	return fmt.Sprintf("%dd %dh", h/24, h%24)
}

func cell(w *Window, now time.Time) (string, string) {
	if w == nil || w.UsedPercentage == nil {
		return "-", "-"
	}
	if w.ResetsAt != 0 && w.ResetsAt*1000 <= float64(now.UnixMilli()) {
		return "0% (reset)", "-"
	}
	left := "-"
	if w.ResetsAt != 0 {
		left = Until(w.ResetsAt, now)
	}
	return fmt.Sprintf("%d%%", jsRound(*w.UsedPercentage)), left
}

func normDir(d string) string {
	if d == "" {
		return ""
	}
	return strings.ToLower(accounts.Norm(d))
}

// sameAccountDir: an account folder and a CLAUDE_CONFIG_DIR value name the same account ("" and an
// explicit ~/.claude are both the main account).
func sameAccountDir(p paths.Paths, accDir, configDir string) bool {
	main := normDir(p.ClaudeMain)
	norm := func(d string) string {
		if d = normDir(d); d == main {
			return ""
		}
		return d
	}
	return norm(accDir) == norm(configDir)
}

// UsageTable is the /usage-all table (Claude accounts only); currentDir marks this session's account.
func UsageTable(p paths.Paths, currentDir string, now time.Time) string {
	list, _ := accounts.Load(p)
	rows := [][]string{{"Account", "5h used", "5h resets in", "5h pace", "7d used", "7d resets in", "7d pace", "Data from"}}
	for _, a := range list {
		if a.Agent != "claude" {
			continue
		}
		tag := "  " + a.Name
		if sameAccountDir(p, a.Dir, currentDir) {
			tag = "* " + a.Name
		}
		s, ok := ReadSnapshot(p, a.Name)
		if !ok {
			rows = append(rows, []string{tag, "no data yet - open this account once", "", "", "", ""})
			continue
		}
		u5, r5 := cell(s.FiveHour, now)
		u7, r7 := cell(s.SevenDay, now)
		p5, p7 := "-", "-"
		history := ReadHistory(p, a.Name)
		if s.FiveHour != nil && (s.FiveHour.ResetsAt == 0 || s.FiveHour.ResetsAt*1000 > float64(now.UnixMilli())) {
			if pace, found := Predict(history, "5h", s.FiveHour.ResetsAt, now); found {
				p5 = PaceText(pace)
			}
		}
		if s.SevenDay != nil && (s.SevenDay.ResetsAt == 0 || s.SevenDay.ResetsAt*1000 > float64(now.UnixMilli())) {
			if pace, found := Predict(history, "7d", s.SevenDay.ResetsAt, now); found {
				p7 = PaceText(pace)
			}
		}
		rows = append(rows, []string{tag, u5, r5, p5, u7, r7, p7, ago(now.UnixMilli() - s.UpdatedAt)})
	}
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, c := range r {
			if n := len([]rune(c)); n > widths[i] {
				widths[i] = n
			}
		}
	}
	format := func(r []string) string {
		cells := make([]string, len(r))
		for i, c := range r {
			cells[i] = c + strings.Repeat(" ", widths[i]-len([]rune(c)))
		}
		return strings.TrimRight(strings.Join(cells, "  "), " ")
	}
	var b strings.Builder
	b.WriteString(format(rows[0]) + "\n")
	dashes := make([]string, len(widths))
	for i, w := range widths {
		dashes[i] = strings.Repeat("-", w)
	}
	b.WriteString(strings.Join(dashes, "  ") + "\n")
	for _, r := range rows[1:] {
		b.WriteString(format(r) + "\n")
	}
	b.WriteString("\n* = account of this session. Numbers update while an account is in use.\n")
	return b.String()
}
