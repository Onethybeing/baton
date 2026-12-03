package fanout

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func workerNote(r *Run, t Task) string {
	return strings.Join([]string{fmt.Sprintf("# You are worker %s of a fan-out", t.ID), "",
		fmt.Sprintf("Several agents work on one goal in parallel, each in its own git worktree. This folder is yours (branch `%s`).", r.Branch(t.ID)), "",
		"1. Read `.fanout/brief.md` (shared by all workers) and `.fanout/card.md` (your task).",
		"2. Change only the files your card says you own. If you must touch anything else, keep it minimal and say so in your result.",
		"3. Do not ask questions: make reasonable choices and record them in your result. Do not push, merge or open pull requests.",
		"4. When done, run the check from your card, then commit your work on this branch (if committing fails, leave the changes; the lead commits them).",
		"5. Last step: write `.fanout/result.md`, at most 300 words: what you changed (files), decisions and assumptions,",
		"   check result, and anything the lead must know to merge (interfaces you created or changed, open issues).", ""}, "\n")
}

// addWorktree creates the worker's worktree and branch (once) and copies brief, card and
// instructions into <worktree>/.fanout/ (inside the worktree: Codex/Copilot sandboxes may not read outside it).
func addWorktree(r *Run, t Task) error {
	wt := r.Worktree(t.ID)
	if _, err := os.Stat(wt); err != nil {
		os.MkdirAll(filepath.Dir(wt), 0o755)
		if _, err := git(r.Repo, "worktree", "add", "-q", "-b", r.Branch(t.ID), wt, r.Base); err != nil {
			return fmt.Errorf("git worktree add failed for task %s: %v", t.ID, err)
		}
	}
	d := filepath.Join(wt, ".fanout")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	copyFile := func(from, to string) error {
		b, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	}
	if err := copyFile(filepath.Join(r.Dir, "brief.md"), filepath.Join(d, "brief.md")); err != nil {
		return err
	}
	if err := copyFile(filepath.Join(r.Dir, fmt.Sprintf("card-%s.md", t.ID)), filepath.Join(d, "card.md")); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d, "WORKER.md"), []byte(workerNote(r, t)), 0o644)
}

var reExcluded = regexp.MustCompile(`(?m)^/\.fanout/\r?$`)

// excludeFanoutDir keeps every worktree's .fanout/ out of git (info/exclude is shared by worktrees).
func excludeFanoutDir(repo string) {
	common, err := git(repo, "rev-parse", "--git-common-dir")
	if err != nil || common == "" {
		return
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(repo, common)
	}
	f := filepath.Join(common, "info", "exclude")
	os.MkdirAll(filepath.Dir(f), 0o755)
	b, _ := os.ReadFile(f)
	if reExcluded.Match(b) {
		return
	}
	prefix := ""
	if len(b) > 0 && !strings.HasSuffix(string(b), "\n") {
		prefix = "\n"
	}
	fh, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		fh.WriteString(prefix + "/.fanout/\n")
		fh.Close()
	}
}
