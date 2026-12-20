package claude

import (
	"fmt"
	"strings"
	"time"
)

// Budget: the account's usage as Claude should see it, so it can plan to finish cleanly before a
// window runs out. hook=true is the per-prompt reminder: silent below 50% (no tokens spent), one line
// from 50%, plus advice from 80%. Repeated reminders work better than one stated budget (BudgetThinker,
// arXiv:2508.17196). It never suggests another account: the point is finishing well, not more usage.
func Budget(name string, s Snapshot, ok bool, now time.Time, hook bool) string {
	return BudgetWithHistory(name, s, nil, ok, now, hook)
}

// BudgetWithHistory formats a budget and, when the trend is usable, its burn rate.
func BudgetWithHistory(name string, s Snapshot, history []Point, ok bool, now time.Time, hook bool) string {
	type part struct {
		label string
		w     *Window
	}
	worst := 0.0
	var parts []string
	for _, x := range []part{{"5h", s.FiveHour}, {"7d", s.SevenDay}} {
		if x.w == nil || x.w.UsedPercentage == nil {
			continue
		}
		used, reset := *x.w.UsedPercentage, ""
		switch {
		case x.w.ResetsAt != 0 && x.w.ResetsAt*1000 <= float64(now.UnixMilli()):
			used = 0 // that window has reset since the snapshot
		case x.w.ResetsAt != 0:
			reset = ", resets in " + Until(x.w.ResetsAt, now)
		}
		worst = max(worst, used)
		partText := fmt.Sprintf("%s %d%% used%s", x.label, jsRound(used), reset)
		if x.w.ResetsAt == 0 || x.w.ResetsAt*1000 > float64(now.UnixMilli()) {
			if pace, found := Predict(history, x.label, x.w.ResetsAt, now); found {
				partText += ", " + PaceText(pace)
			}
		}
		parts = append(parts, partText)
	}
	if !ok || len(parts) == 0 {
		if hook {
			return ""
		}
		return fmt.Sprintf("Account %s: no usage data yet (it appears after Claude has run once with baton's status line).\n", name)
	}
	if hook && worst < 50 {
		return ""
	}
	line := fmt.Sprintf("[baton] Claude account %s: %s.", name, strings.Join(parts, "; "))
	switch {
	case worst >= 95:
		line += " Nearly out: finish the current step now, leave the code working, and record what is left with `baton note todo <text>`."
	case worst >= 80:
		line += " Plan to finish cleanly before the limit: complete the current step before starting large new changes, commit or note progress (`baton note`) as you go."
	}
	return line + "\n"
}
