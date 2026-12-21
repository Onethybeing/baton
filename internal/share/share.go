// Package share makes an extra Claude account share history, memory, skills and plugins with the
// main one (links), keeps settings.json and CLAUDE.md in step (newest copy wins), and deletes an
// account folder without ever touching what its links point to.
package share

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/paths"
)

// Dirs are linked to the main account's folders; Files are copied, newest wins.
var (
	Dirs  = []string{"projects", "file-history", "skills", "plugins", "commands", "agents", "rules", "output-styles"}
	Files = []string{"settings.json", "CLAUDE.md"}
)

// Sync links dir's shared folders to the main account and syncs the shared files.
// A folder that already has its own files is left alone; the returned notes say so.
func Sync(p paths.Paths, dir string) ([]string, error) {
	if dir == "" || accounts.Norm(dir) == accounts.Norm(p.ClaudeMain) {
		return nil, nil
	}
	if sep, err := separate(p, dir); err != nil || sep {
		return nil, err // unknown means do not share
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var notes []string
	for _, name := range Dirs {
		src, dst := filepath.Join(p.ClaudeMain, name), filepath.Join(dir, name)
		if err := os.MkdirAll(src, 0o755); err != nil {
			return notes, err
		}
		if IsLink(dst) {
			continue
		}
		if st, err := os.Lstat(dst); err == nil {
			if !st.IsDir() || !empty(dst) {
				notes = append(notes, fmt.Sprintf("note: %s has its own files, not linking it", dst))
				continue
			}
			if err := os.Remove(dst); err != nil {
				return notes, err
			}
		}
		if err := link(src, dst); err != nil {
			return notes, fmt.Errorf("link %s: %w", dst, err)
		}
	}
	for _, name := range Files {
		a, b := filepath.Join(p.ClaudeMain, name), filepath.Join(dir, name)
		sa, ea := os.Stat(a)
		sb, eb := os.Stat(b)
		var err error
		switch {
		case ea != nil && eb != nil:
		case eb != nil:
			err = copyFile(a, b)
		case ea != nil:
			err = copyFile(b, a)
		case sa.ModTime().After(sb.ModTime()):
			err = copyFile(a, b)
		case sb.ModTime().After(sa.ModTime()):
			err = copyFile(b, a)
		}
		if err != nil {
			return notes, err
		}
	}
	return notes, nil
}

func separate(p paths.Paths, dir string) (bool, error) {
	list, err := accounts.Load(p)
	if err != nil {
		return false, err
	}
	for _, a := range list {
		if a.Separate && accounts.Norm(a.Dir) == accounts.Norm(dir) {
			return true, nil
		}
	}
	return false, nil
}

// ChatPaths: where acc's Claude chats live, the same folder Claude itself reads: its own when it is
// separate or keeps a real (not linked) projects folder, else the shared one.
func ChatPaths(p paths.Paths, acc accounts.Account) paths.Paths {
	if acc.Dir == "" || accounts.Norm(acc.Dir) == accounts.Norm(p.ClaudeMain) {
		return p
	}
	own := filepath.Join(acc.Dir, "projects")
	// own chats: separate, a real folder, or a link the user pointed somewhere other than main's projects
	if _, err := os.Lstat(own); acc.Separate || err == nil && (!IsLink(own) || !sameDir(own, filepath.Join(p.ClaudeMain, "projects"))) {
		p.ClaudeMain = acc.Dir
	}
	return p
}

// Unlink removes the account's links to the shared folders (only the links: the shared files stay
// in the main account). Used when an account becomes separate.
func Unlink(p paths.Paths, dir string) error {
	if dir == "" || accounts.Norm(dir) == accounts.Norm(p.ClaudeMain) {
		return fmt.Errorf("refusing to unlink the main account")
	}
	for _, name := range Dirs {
		f := filepath.Join(dir, name)
		if !IsLink(f) || !sameDir(f, filepath.Join(p.ClaudeMain, name)) { // keep links the user pointed elsewhere
			continue
		}
		if err := os.Remove(f); err != nil {
			return fmt.Errorf("could not unlink %s: %w", f, err)
		}
	}
	return nil
}

// sameDir: a and b lead to the same folder (links followed).
func sameDir(a, b string) bool {
	sa, ea := os.Stat(a)
	sb, eb := os.Stat(b)
	return ea == nil && eb == nil && os.SameFile(sa, sb)
}

func empty(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = f.Readdirnames(1)
	return err == io.EOF
}

// copyFile copies and keeps the modification time (as Copy-Item did), so the next sync is a no-op.
func copyFile(from, to string) error {
	st, err := os.Stat(from)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		return err
	}
	return os.Chtimes(to, st.ModTime(), st.ModTime())
}

// RemoveAccountDir deletes an account folder: links inside it are removed first (never followed),
// and nothing is deleted if a link can't be removed. Refuses the main account, the home folder
// and a tool's own login folder.
func RemoveAccountDir(p paths.Paths, dir string) error {
	if dir == "" {
		return nil
	}
	n := accounts.Norm(dir)
	if accounts.IsToolDir(p, dir) {
		return fmt.Errorf("refusing to delete %s", dir)
	}
	for _, d := range []string{p.ClaudeMain, p.UserHome} {
		if n == accounts.Norm(d) {
			return fmt.Errorf("refusing to delete %s", dir)
		}
	}
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if IsLink(full) {
			if err := os.Remove(full); err != nil {
				return fmt.Errorf("could not unlink %s; kept %s: %w", full, dir, err)
			}
		}
	}
	entries, _ = os.ReadDir(dir)
	for _, e := range entries {
		if IsLink(filepath.Join(dir, e.Name())) {
			return fmt.Errorf("could not unlink shared folders; kept %s", dir)
		}
	}
	return os.RemoveAll(dir)
}
