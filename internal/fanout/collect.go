package fanout

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Onethybeing/baton/internal/paths"
)

// Collect commits leftovers, merges finished branches into fan/<run>/all (in its own worktree, so
// the user's folder is untouched), aborts and reports conflicts, and prints each worker's result.
func Collect(p paths.Paths, r *Run, w io.Writer) error {
	mergeWt, target := r.MergeWorktree(), r.MergeBranch()
	if !fileExists(mergeWt) {
		var err error
		if _, e := git(r.Repo, "rev-parse", "--verify", "-q", target); e == nil {
			_, err = git(r.Repo, "worktree", "add", "-q", mergeWt, target)
		} else {
			_, err = git(r.Repo, "worktree", "add", "-q", "-b", target, mergeWt, r.Base)
		}
		if err != nil {
			return fmt.Errorf("Could not create the merge worktree: %v", err)
		}
	}
	fmt.Fprintf(w, "# Fan-out results · %s\nMerge branch: %s   worktree: %s\n\n", r.Goal, target, mergeWt)
	var pending []string
	for _, t := range r.Tasks {
		s := LiveState(r, t.ID)
		wt, br := r.Worktree(t.ID), r.Branch(t.ID)
		if Active[s.Status] {
			pending = append(pending, string(t.ID))
			fmt.Fprintf(w, "## #%s %s — still %s, not merged\n\n", t.ID, t.Title, s.Status)
			continue
		}
		if !fileExists(wt) {
			fmt.Fprintf(w, "## #%s %s — never started\n\n", t.ID, t.Title)
			continue
		}
		if dirty, _ := git(wt, "status", "--porcelain"); dirty != "" {
			git(wt, "add", "-A")
			if _, err := git(wt, "commit", "-q", "-m", fmt.Sprintf("fanout %s: %s (worker %s)", r.ID, t.Title, t.ID)); err != nil {
				fmt.Fprintf(w, "(could not commit leftovers of #%s: %s)\n", t.ID, short(err.Error(), 120))
			}
		}
		result := "(no result.md written)"
		if b, err := os.ReadFile(r.ResultFile(t.ID)); err == nil {
			result = strings.TrimSpace(string(b))
		}
		stat, _ := git(r.Repo, "diff", "--shortstat", r.Base+"..."+br)
		if stat = strings.TrimSpace(stat); stat == "" {
			stat = "no changes"
		}
		count, _ := git(r.Repo, "rev-list", "--count", r.Base+".."+br) // checked after the leftovers commit
		var state string
		switch {
		case strings.TrimSpace(count) == "0":
			state = "nothing to merge"
		case isAncestor(mergeWt, br):
			state = "already merged"
		default:
			if _, err := git(mergeWt, "merge", "--no-ff", "--no-edit", "-m", fmt.Sprintf("Merge fan-out worker %s: %s", t.ID, t.Title), br); err == nil {
				state = "merged"
			} else {
				files, _ := git(mergeWt, "diff", "--name-only", "--diff-filter=U")
				git(mergeWt, "merge", "--abort")
				list := strings.Join(strings.Fields(files), ", ")
				if list == "" {
					list = "(see git)"
				}
				state = fmt.Sprintf("CONFLICT in %s: not merged; merge %s by hand", list, br)
			}
		}
		if s.Status == "failed" {
			last := "-"
			if a := LastActions(r, t.ID, 1); len(a) > 0 {
				last = a[0]
			}
			fmt.Fprintf(w, "(worker %s failed; last log line: %s)\n", t.ID, last)
		}
		acc, _ := account(p, t.Account)
		fmt.Fprintf(w, "## #%s %s — %s, %s\n%s%s·%s · %s%s\n\n%s\n\n", t.ID, t.Title, s.Status, state, cDim, acc.Agent, t.Account, stat, cR, result)
	}
	if len(pending) > 0 {
		fmt.Fprintf(w, "Workers %s are still running: collect again when they finish.\n", strings.Join(pending, ", "))
	} else {
		fmt.Fprintf(w, "Next: run the project's checks in %s, fix what breaks there, then ask the user before pushing %s.\n", mergeWt, target)
	}
	return nil
}

func isAncestor(dir, br string) bool {
	_, err := git(dir, "merge-base", "--is-ancestor", br, "HEAD")
	return err == nil
}

// Cleanup removes clean worktrees and the task branches merged into fan/<run>/all (or without
// commits); keeps dirty worktrees, unmerged branches, fan/<run>/all and the run's notes.
func Cleanup(p paths.Paths, r *Run, w io.Writer) {
	for _, t := range r.Tasks {
		if Active[LiveState(r, t.ID).Status] {
			Stop(r, t.ID)
		}
	}
	all := r.MergeBranch()
	_, e := git(r.Repo, "rev-parse", "--verify", "-q", all)
	hasAll := e == nil
	for _, t := range r.Tasks {
		wt, br := r.Worktree(t.ID), r.Branch(t.ID)
		if fileExists(wt) {
			if dirty, _ := git(wt, "status", "--porcelain"); dirty != "" {
				fmt.Fprintf(w, "Kept %s: it has uncommitted changes (run collect first).\n", wt)
				continue
			}
			if _, err := git(r.Repo, "worktree", "remove", "--force", wt); err != nil { // clean; --force only drops the ignored .fanout notes
				fmt.Fprintf(w, "Could not remove %s: %v\n", wt, err)
			} else {
				fmt.Fprintf(w, "Removed %s\n", wt)
			}
		}
		_, notMerged := git(r.Repo, "merge-base", "--is-ancestor", br, all)
		count, _ := git(r.Repo, "rev-list", "--count", r.Base+".."+br)
		if (hasAll && notMerged == nil) || strings.TrimSpace(count) == "0" {
			git(r.Repo, "branch", "-D", br)
			fmt.Fprintf(w, "Deleted branch %s\n", br)
		} else {
			fmt.Fprintf(w, "Kept branch %s: its work is not merged into %s.\n", br, all)
		}
	}
	if mw := r.MergeWorktree(); fileExists(mw) {
		if dirty, _ := git(mw, "status", "--porcelain"); dirty != "" {
			fmt.Fprintf(w, "Kept %s: it has uncommitted changes.\n", mw)
		} else {
			git(r.Repo, "worktree", "remove", "--force", mw)
			fmt.Fprintf(w, "Removed %s\n", mw)
		}
	}
	git(r.Repo, "worktree", "prune")
	fmt.Fprintf(w, "Kept branch %s (the merged result) and the run's notes in %s.\n", all, r.Dir)
}
