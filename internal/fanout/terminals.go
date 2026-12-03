package fanout

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

var reNeedsQuote = regexp.MustCompile(`[\s"&|<>^()%!,;]`)

func quote(a string) string {
	if reNeedsQuote.MatchString(a) {
		return `"` + strings.ReplaceAll(a, `"`, `""`) + `"`
	}
	return a
}

func shq(a string) string { return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'" }

// OpenTerminals opens workers in visible terminals: Windows Terminal (a tab with the dashboard on top
// and one pane per worker, or one tab per worker), tmux on macOS/Linux, else printed commands.
// BATON_FANOUT_DRY=1 prints the Windows Terminal command instead of opening it (tests).
func OpenTerminals(r *Run, ids []ID, dashboard, resume bool) string {
	title := func(id ID) string {
		t, _ := r.Task(string(id))
		return fmt.Sprintf("%s · %s", id, short(t.Title, 22))
	}
	workerCmd := func(id ID) []string {
		c := []string{SelfExe, "fan", "run", r.ID, string(id), "-i"}
		if resume {
			c = append(c, "--resume")
		}
		return c
	}
	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("wt"); err == nil || os.Getenv("BATON_FANOUT_DRY") != "" {
			a := []string{"-w", "0"}
			if dashboard {
				a = append(a, "new-tab", "--title", "fan "+r.ID, "--tabColor", "#2aa198", SelfExe, "fan", "watch", r.ID)
				for i, id := range ids {
					left := len(ids) - i // panes still to place, this one included
					if i == 0 {
						a = append(a, ";", "split-pane", "-H", "--size", "0.78", "--title", title(id), "-d", r.Worktree(id))
					} else {
						a = append(a, ";", "split-pane", "-V", "--size", fmt.Sprintf("%.2f", float64(left)/float64(left+1)), "--title", title(id), "-d", r.Worktree(id))
					}
					a = append(a, workerCmd(id)...)
				}
			} else {
				for i, id := range ids {
					if i > 0 {
						a = append(a, ";")
					}
					a = append(append(a, "new-tab", "--title", title(id), "-d", r.Worktree(id)), workerCmd(id)...)
				}
			}
			// wt treats ';' as a command separator even inside quotes: escape it in every argument
			// except the separators themselves (titles come from the lead's plan.json)
			for i, x := range a {
				if x != ";" {
					a[i] = strings.ReplaceAll(x, ";", `\;`)
				}
			}
			if os.Getenv("BATON_FANOUT_DRY") != "" {
				q := make([]string, len(a))
				for i, x := range a {
					q[i] = quote(x)
				}
				return "DRY wt " + strings.Join(q, " ")
			}
			cmd := exec.Command("wt", a...)
			if err := startDetached(cmd); err == nil {
				cmd.Process.Release()
				return "Opened in Windows Terminal (a new tab in your current window)."
			}
		}
	} else if _, err := exec.LookPath("tmux"); err == nil || os.Getenv("BATON_FANOUT_DRY") != "" {
		s := strings.NewReplacer(".", "-", ":", "-").Replace("fan-" + r.ID)
		join := func(c []string) string {
			q := make([]string, len(c))
			for i, x := range c {
				q[i] = shq(x)
			}
			return strings.Join(q, " ")
		}
		has := os.Getenv("BATON_FANOUT_DRY") == "" && exec.Command("tmux", "has-session", "-t", s).Run() == nil
		var cmds [][]string
		rest := ids
		if !has {
			first := []string{SelfExe, "fan", "watch", r.ID}
			if !dashboard {
				first, rest = workerCmd(ids[0]), ids[1:]
			}
			cmds = append(cmds, []string{"new-session", "-d", "-s", s, "-n", "fan", join(first)})
		}
		for _, id := range rest {
			cmds = append(cmds, []string{"split-window", "-t", s, "-c", r.Worktree(id), join(workerCmd(id))})
		}
		cmds = append(cmds, []string{"select-layout", "-t", s, "tiled"})
		if os.Getenv("BATON_FANOUT_DRY") != "" { // tests: show, don't open
			var lines []string
			for _, c := range cmds {
				lines = append(lines, "DRY tmux "+strings.Join(c, " "))
			}
			return strings.Join(lines, "\n")
		}
		for _, c := range cmds {
			exec.Command("tmux", c...).Run()
		}
		if os.Getenv("TMUX") != "" {
			return fmt.Sprintf("Opened in tmux session %s (switch: tmux switch -t %s).", s, s)
		}
		return fmt.Sprintf("Opened in tmux session %s. Attach with: tmux attach -t %s", s, s)
	}
	var lines []string
	for _, id := range ids {
		q := make([]string, 0)
		for _, x := range workerCmd(id) {
			q = append(q, quote(x))
		}
		lines = append(lines, fmt.Sprintf("  cd %s && %s", quote(r.Worktree(id)), strings.Join(q, " ")))
	}
	return "No Windows Terminal / tmux found. Run each worker in its own terminal:\n" + strings.Join(lines, "\n")
}
