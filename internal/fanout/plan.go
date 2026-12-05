package fanout

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/paths"
)

const (
	cDim = "\x1b[2m"
	cB   = "\x1b[1m"
	cR   = "\x1b[0m"
	cG   = "\x1b[32m"
	cY   = "\x1b[33m"
	cRed = "\x1b[31m"
	cC   = "\x1b[36m"
	cM   = "\x1b[35m"
)

var reANSI = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func pad(s string, n int) string {
	if l := len([]rune(reANSI.ReplaceAllString(s, ""))); l < n {
		return s + strings.Repeat(" ", n-l)
	}
	return s
}

func tokens(f string) int {
	b, err := os.ReadFile(f)
	if err != nil {
		return 0
	}
	return int(math.Round(float64(len([]rune(string(b)))) / 4))
}

type room struct {
	five, seven *int
	age         time.Duration
}

// usageRoom: a Claude account's 5h/7d used % from its status line snapshot.
func usageRoom(p paths.Paths, a accounts.Account) (room, bool) {
	if a.Agent != "claude" {
		return room{}, false
	}
	s, ok := claude.ReadSnapshot(p, a.Name)
	if !ok {
		return room{}, false
	}
	now := time.Now()
	pct := func(w *claude.Window) *int {
		if w == nil || w.UsedPercentage == nil {
			return nil
		}
		v := int(math.Floor(*w.UsedPercentage + 0.5))
		if w.ResetsAt != 0 && w.ResetsAt*1000 <= float64(now.UnixMilli()) {
			v = 0
		}
		return &v
	}
	age := time.Duration(0)
	if s.UpdatedAt != 0 {
		age = now.Sub(time.UnixMilli(s.UpdatedAt))
	}
	return room{pct(s.FiveHour), pct(s.SevenDay), age}, true
}

func ago(d time.Duration) string {
	m := int(d.Minutes())
	if m < 60 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh %dm", m/60, m%60)
}

// AccountsTable: accounts, agents, models and current usage, for the lead's assignment.
func AccountsTable(p paths.Paths, w io.Writer) {
	inst := map[string]bool{}
	for _, a := range agents.Installed(p, false) {
		inst[a] = true
	}
	list, _ := accounts.Load(p)
	fmt.Fprintf(w, "%s%s%s%s%snote\n", pad("account", 16), pad("agent", 9), pad("model", 10), pad("5h used", 9), pad("7d used", 9))
	for _, a := range list {
		u, has := usageRoom(p, a)
		note := ""
		switch {
		case !inst[a.Agent]:
			note = "not installed"
		case a.Agent != "claude":
			note = "usage not tracked"
		case !has:
			note = "no usage data yet"
		case u.age > 6*time.Hour:
			note = "usage data " + ago(u.age) + " old"
		case u.five != nil && *u.five >= 85:
			note = "nearly full: avoid"
		}
		cell := func(v *int) string {
			if v == nil {
				return "-"
			}
			return fmt.Sprintf("%d%%", *v)
		}
		model := a.Model
		if model == "" {
			model = "-"
		}
		fmt.Fprintf(w, "%s%s%s%s%s%s\n", pad(a.Name, 16), pad(a.Agent, 9), pad(model, 10), pad(cell(u.five), 9), pad(cell(u.seven), 9), note)
	}
}

var reTaskID = regexp.MustCompile(`(?i)^[a-z0-9-]+$`)

// CheckPlan: errors stop the start; warnings (possible file overlaps) are shown.
func CheckPlan(p paths.Paths, r *Run) (errs, warns []string) {
	if _, err := os.Stat(filepath.Join(r.Dir, "brief.md")); err != nil {
		errs = append(errs, "brief.md is missing.")
	}
	if len(r.Tasks) == 0 {
		errs = append(errs, "plan.json has no tasks.")
	}
	if len(r.Tasks) > 8 {
		errs = append(errs, "At most 8 workers.")
	}
	list, _ := accounts.Load(p)
	names := map[string]bool{}
	for _, a := range list {
		names[a.Name] = true
	}
	seen := map[ID]bool{}
	for _, t := range r.Tasks {
		if !reTaskID.MatchString(string(t.ID)) {
			errs = append(errs, fmt.Sprintf("Task id '%s': use letters, digits or -.", t.ID))
		}
		if seen[t.ID] {
			errs = append(errs, fmt.Sprintf("Task id %s is used twice.", t.ID))
		}
		seen[t.ID] = true
		if t.Title == "" {
			errs = append(errs, fmt.Sprintf("Task %s has no title.", t.ID))
		}
		if !names[t.Account] {
			errs = append(errs, fmt.Sprintf("Task %s: account '%s' does not exist.", t.ID, t.Account))
		}
		if _, err := os.Stat(filepath.Join(r.Dir, fmt.Sprintf("card-%s.md", t.ID))); err != nil {
			errs = append(errs, fmt.Sprintf("card-%s.md is missing.", t.ID))
		}
		if len(t.Owns) == 0 {
			warns = append(warns, fmt.Sprintf("Task %s owns no files.", t.ID))
		}
	}
	base := func(s string) string {
		s = strings.ReplaceAll(s, `\`, "/")
		if i := strings.IndexAny(s, "*?[{"); i >= 0 {
			s = s[:i]
		}
		return strings.TrimRight(s, "/")
	}
	dup := map[string]bool{}
	for i := 0; i < len(r.Tasks); i++ {
		for j := i + 1; j < len(r.Tasks); j++ {
			for _, a := range r.Tasks[i].Owns {
				for _, b := range r.Tasks[j].Owns {
					x, y := base(a), base(b)
					if x == y || x == "" || y == "" || strings.HasPrefix(x, y+"/") || strings.HasPrefix(y, x+"/") {
						w := fmt.Sprintf("Tasks %s and %s may touch the same files (%s / %s).", r.Tasks[i].ID, r.Tasks[j].ID, a, b)
						if !dup[w] {
							dup[w] = true
							warns = append(warns, w)
						}
					}
				}
			}
		}
	}
	return errs, warns
}

// PrintPlan prints the plan table; false when the plan has errors.
func PrintPlan(p paths.Paths, r *Run, w io.Writer) bool {
	errs, warns := CheckPlan(p, r)
	fmt.Fprintf(w, "\n %sFAN-OUT PLAN%s  %s   %srun %s%s\n", cB, cR, short(r.Goal, 60), cDim, r.ID, cR)
	line := " " + strings.Repeat("─", 96)
	fmt.Fprintln(w, line)
	fmt.Fprintf(w, " %s%s%s%s%sWhy%s\n", cDim, pad("#", 4), pad("Task", 22), pad("Owns", 26), pad("Agent · account", 24), cR)
	for _, t := range r.Tasks {
		acc, ok := account(p, t.Account)
		agent := "?"
		if ok {
			agent = acc.Agent
		}
		who := agent
		if t.Model != "" {
			who += " " + t.Model
		}
		who += " · " + t.Account
		extra := ""
		if u, has := usageRoom(p, acc); ok && has && u.five != nil {
			extra = fmt.Sprintf("%s (5h %d%%)%s", cDim, *u.five, cR)
		}
		fmt.Fprintf(w, " %s%s%s%s%s%s\n", pad(string(t.ID), 4), pad(short(t.Title, 20), 22), pad(short(strings.Join(t.Owns, " "), 24), 26), pad(short(who, 22), 24), short(t.Why, 30), extra)
	}
	fmt.Fprintln(w, line)
	sum := 0
	for _, t := range r.Tasks {
		sum += tokens(filepath.Join(r.Dir, fmt.Sprintf("card-%s.md", t.ID)))
	}
	avg := 0
	if len(r.Tasks) > 0 {
		avg = int(math.Round(float64(sum) / float64(len(r.Tasks))))
	}
	base := r.Base
	if len(base) > 8 {
		base = base[:8]
	}
	fmt.Fprintf(w, " %sShared brief ~%d tokens · cards ~%d tokens each · base %s%s\n", cDim, tokens(filepath.Join(r.Dir, "brief.md")), avg, base, cR)
	for _, x := range warns {
		fmt.Fprintf(w, " %s! %s%s\n", cY, x, cR)
	}
	for _, x := range errs {
		fmt.Fprintf(w, " %s✖ %s%s\n", cRed, x, cR)
	}
	return len(errs) == 0
}
