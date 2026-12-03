// Package bundle moves work between PCs or people (`baton handoff --export / --import`): one zip
// with the handoff note, a git patch of uncommitted changes, new untracked files and the base commit.
// No credentials and no full transcripts go in (only the handoff note's summary).
package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

var reOldBundle = regexp.MustCompile(`-handoff-\d{8}-\d{4}\.zip$`)

type meta struct {
	Base    string `json:"base"`
	Branch  string `json:"branch"`
	Folder  string `json:"folder"`
	Created string `json:"created"`
}

func gitOut(dir string, args ...string) (string, error) {
	c := exec.Command("git", args...)
	c.Dir = dir
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Root is the git repository root of dir.
func Root(dir string) (string, error) {
	out, err := gitOut(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", errors.New("not inside a git repository")
	}
	return filepath.FromSlash(strings.TrimSpace(out)), nil
}

// Export writes the bundle for the repository containing folder to out.
func Export(p paths.Paths, folder, out, account string) error {
	root, err := Root(folder)
	if err != nil {
		return err
	}
	base, err := gitOut(root, "rev-parse", "HEAD")
	if err != nil {
		return errors.New("the repository has no commits yet")
	}
	branch, _ := gitOut(root, "rev-parse", "--abbrev-ref", "HEAD")
	// the chat is filed under the folder Claude was started in: look where export runs first (a
	// subfolder, or another spelling of the path such as a Windows short name), then at the root
	id, chatFolder := "", root
	for _, f := range []string{folder, root} {
		if chats := claude.RecentChats(p, f, 1, 0); len(chats) > 0 {
			id, chatFolder = chats[0].ID, f
			break
		}
	}
	if _, err := agents.Handoff(p, chatFolder, "claude", account, id, ""); err != nil {
		return err
	}
	notes, err := os.ReadFile(agents.HandoffFile(p, chatFolder))
	if err != nil {
		return err
	}
	// fixed options, so the user's diff settings (noprefix, colors, external diff) can't break the patch
	patch, err := gitOut(root, "diff", "--binary", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "HEAD")
	if err != nil {
		return err
	}
	untracked, err := gitOut(root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return err
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	z := zip.NewWriter(f)
	put := func(name string, data []byte) error {
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	m, _ := json.MarshalIndent(meta{strings.TrimSpace(base), strings.TrimSpace(branch), filepath.Base(root), time.Now().UTC().Format(time.RFC3339)}, "", "  ")
	for _, e := range []struct {
		name string
		data []byte
	}{{"bundle.json", m}, {"NOTES.md", notes}, {"changes.patch", []byte(patch)}} {
		if err := put(e.name, e.data); err != nil {
			return err
		}
	}
	for _, rel := range strings.Split(untracked, "\x00") {
		if rel == "" || strings.HasSuffix(rel, "/") || reOldBundle.MatchString(rel) {
			continue // nested repositories, and earlier handoff zips written into the repo
		}
		full := filepath.Join(root, filepath.FromSlash(rel))
		if st, err := os.Lstat(full); err != nil || !st.Mode().IsRegular() {
			continue // symlinks (could point at files outside the repo, such as credentials) and folders
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		if err := put("files/"+rel, data); err != nil {
			return err
		}
	}
	return z.Close()
}

// safeRel accepts only plain relative paths inside the repository: no "..", no absolute or drive
// paths, no backslashes (Windows would treat them as separators) and nothing under .git (hooks there
// would run code).
func safeRel(name string) (string, error) {
	bad := fmt.Errorf("unsafe path in bundle: %s", name)
	rel := strings.TrimPrefix(name, "files/")
	if rel == "" || strings.ContainsAny(rel, `\:`) {
		return "", bad
	}
	clean := path.Clean(rel)
	if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", bad
	}
	if first := strings.SplitN(clean, "/", 2)[0]; strings.EqualFold(first, ".git") {
		return "", bad
	}
	local := filepath.FromSlash(clean)
	if !filepath.IsLocal(local) {
		return "", bad
	}
	return local, nil
}

// Import applies a bundle to the repository containing folder and saves its notes for the next
// agent. Everything is checked before anything is written; existing files are never overwritten.
func Import(p paths.Paths, folder, file string) (string, error) {
	root, err := Root(folder)
	if err != nil {
		return "", err
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", err
	}
	defer z.Close()
	read := func(f *zip.File) ([]byte, error) {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, 200<<20))
	}
	var m meta
	var notes, patch []byte
	files := map[string][]byte{}
	for _, f := range z.File {
		data, err := read(f)
		if err != nil {
			return "", err
		}
		switch {
		case f.Name == "bundle.json":
			json.Unmarshal(data, &m)
		case f.Name == "NOTES.md":
			notes = data
		case f.Name == "changes.patch":
			patch = data
		case strings.HasPrefix(f.Name, "files/") && !strings.HasSuffix(f.Name, "/"):
			rel, err := safeRel(f.Name)
			if err != nil {
				return "", err
			}
			files[rel] = data
		}
	}
	if m.Base == "" {
		return "", errors.New("not a baton handoff bundle (no bundle.json)")
	}
	if _, err := gitOut(root, "cat-file", "-e", m.Base+"^{commit}"); err != nil {
		return "", fmt.Errorf("the bundle's base commit %s is not in this repository (fetch or pull it first)", m.Base[:min(12, len(m.Base))])
	}
	for rel := range files {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			return "", fmt.Errorf("%s already exists here; not overwriting it", rel)
		}
	}
	var patchFile string
	if len(bytes.TrimSpace(patch)) > 0 {
		tmp, err := os.CreateTemp("", "baton-*.patch")
		if err != nil {
			return "", err
		}
		tmp.Write(patch)
		tmp.Close()
		patchFile = tmp.Name()
		defer os.Remove(patchFile)
		if _, err := gitOut(root, "apply", "--check", patchFile); err != nil {
			return "", fmt.Errorf("the changes don't apply cleanly here: %v", err)
		}
	}
	if patchFile != "" {
		if _, err := gitOut(root, "apply", patchFile); err != nil {
			return "", err
		}
	}
	for rel, data := range files {
		target := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return "", err
		}
	}
	note := agents.HandoffFile(p, root)
	if err := os.MkdirAll(filepath.Dir(note), 0o755); err != nil {
		return "", err
	}
	if err := fsx.WriteAtomic(note, notes); err != nil {
		return "", err
	}
	return "Continue the work in this folder. Read the handoff notes from the previous coding agent first: " + note, nil
}
