package accounts

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/Onethybeing/baton/internal/fsx"
	"github.com/Onethybeing/baton/internal/paths"
)

// ToolHome: each other tool's own login folder under the home folder; its first account uses it.
var ToolHome = map[string]string{"codex": ".codex", "copilot": ".copilot", "gemini": ".gemini", "opencode": filepath.Join(".local", "share", "opencode")}

var (
	reUnsafe = regexp.MustCompile(`[^a-z0-9_-]`)
	reModel  = regexp.MustCompile(`^[A-Za-z0-9._\[\]-]+$`)
	efforts  = []string{"low", "medium", "high", "xhigh", "max"}
)

// SafeName lowercases a typed name and keeps letters, digits, _ and - (at most 32).
func SafeName(n string) string {
	s := reUnsafe.ReplaceAllString(strings.ToLower(strings.TrimSpace(n)), "")
	if len(s) > 32 {
		s = s[:32]
	}
	return s
}

// Norm makes paths comparable: absolute, no trailing separator, lowercase on Windows.
func Norm(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		p = a
	}
	p = strings.TrimRight(filepath.Clean(p), `\/`)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// Under reports whether path p is folder f or inside it.
func Under(p, f string) bool {
	a, b := Norm(p), Norm(f)
	return a == b || strings.HasPrefix(a, b+string(filepath.Separator))
}

func find(list []Account, name string) (int, error) {
	for i, a := range list {
		if a.Name == name {
			return i, nil
		}
	}
	return -1, fmt.Errorf("No account '%s'.", name)
}

func taken(list []Account, name string) bool {
	for _, a := range list {
		if strings.EqualFold(a.Name, name) {
			return true
		}
	}
	return false
}

// Add creates an account. The first account of Codex/Copilot uses the tool's own login folder;
// every other account gets a folder no account uses and that isn't on disk yet (-2, -3, ...).
func Add(p paths.Paths, name, agent string) (Account, error) {
	list, err := Load(p)
	if err != nil {
		return Account{}, err
	}
	name = SafeName(name)
	if name == "" {
		return Account{}, fmt.Errorf("Use letters or numbers.")
	}
	if taken(list, name) {
		return Account{}, fmt.Errorf("'%s' already exists.", name)
	}
	if agent == "" {
		agent = "claude"
	}
	if agent != "claude" && ToolHome[agent] == "" {
		return Account{}, fmt.Errorf("Unknown agent '%s'.", agent)
	}
	var dir string
	first := true
	for _, a := range list {
		if a.Agent == agent {
			first = false
		}
	}
	if agent != "claude" && first {
		dir = ToolDir(p, agent)
	} else {
		base := filepath.Join(p.UserHome, ".claude-"+name)
		if agent != "claude" {
			base = filepath.Join(p.UserHome, "."+agent+"-"+name)
		}
		dir = base
		for n := 2; ; n++ {
			final := dir
			switch agent { // these tools' home variable names the folder that holds their data folder
			case "gemini":
				final = filepath.Join(dir, ".gemini")
			case "opencode":
				final = filepath.Join(dir, "opencode")
			}
			used := fsx.Exists(dir)
			for _, a := range list {
				if a.Dir != "" && (Norm(a.Dir) == Norm(final) || Norm(a.Dir) == Norm(dir)) {
					used = true
				}
			}
			if !used {
				dir = final
				break
			}
			dir = fmt.Sprintf("%s-%d", base, n)
		}
	}
	acc := Account{Name: name, Dir: dir, Folders: []string{}, Agent: agent}
	return acc, Save(p, append(list, acc))
}

// ToolDir: a tool's own data folder (its first account). OpenCode follows the user's XDG_DATA_HOME.
func ToolDir(p paths.Paths, agent string) string {
	if xdg := os.Getenv("XDG_DATA_HOME"); agent == "opencode" && xdg != "" {
		return filepath.Join(xdg, "opencode")
	}
	return filepath.Join(p.UserHome, ToolHome[agent])
}

// IsToolDir: dir is a tool's own data folder, which baton must never delete.
func IsToolDir(p paths.Paths, dir string) bool {
	for agent, h := range ToolHome {
		if Norm(dir) == Norm(ToolDir(p, agent)) || Norm(dir) == Norm(filepath.Join(p.UserHome, h)) {
			return true
		}
	}
	return false
}

// Rename changes an account's name; its folder stays.
func Rename(p paths.Paths, old, newName string) error {
	list, err := Load(p)
	if err != nil {
		return err
	}
	i, err := find(list, old)
	if err != nil {
		return err
	}
	name := SafeName(newName)
	if name == "" {
		return fmt.Errorf("Use letters or numbers.")
	}
	if !strings.EqualFold(name, list[i].Name) && taken(list, name) {
		return fmt.Errorf("'%s' already exists.", name)
	}
	list[i].Name = name
	return Save(p, list)
}

// Remove deletes an account from the list. It returns the folder the caller may delete
// (toDelete), or, for a tool's own login folder, that folder in kept (never delete it).
func Remove(p paths.Paths, name string) (kept, toDelete string, err error) {
	list, err := Load(p)
	if err != nil {
		return "", "", err
	}
	i, err := find(list, name)
	if err != nil {
		return "", "", err
	}
	a := list[i]
	if a.Dir == "" && a.Agent == "claude" {
		return "", "", fmt.Errorf("'%s' is the main account (~/.claude) and can't be deleted. You can rename it.", a.Name)
	}
	if err := Save(p, append(list[:i:i], list[i+1:]...)); err != nil {
		return "", "", err
	}
	if IsToolDir(p, a.Dir) {
		return a.Dir, "", nil
	}
	return "", a.Dir, nil
}

// Bind makes folder (and everything below it) preselect the account; a folder has one account.
func Bind(p paths.Paths, name, folder string) error {
	list, err := Load(p)
	if err != nil {
		return err
	}
	i, err := find(list, name)
	if err != nil {
		return err
	}
	f, _ := filepath.Abs(folder)
	for j := range list {
		var keep []string
		for _, g := range list[j].Folders {
			if Norm(g) != Norm(f) {
				keep = append(keep, g)
			}
		}
		list[j].Folders = keep
	}
	list[i].Folders = append(list[i].Folders, f)
	return Save(p, list)
}

// Unbind removes every rule that covers folder; returns "rule -> account" lines.
func Unbind(p paths.Paths, folder string) ([]string, error) {
	list, err := Load(p)
	if err != nil {
		return nil, err
	}
	var removed []string
	for j := range list {
		keep := []string{}
		for _, g := range list[j].Folders {
			if Under(folder, g) {
				removed = append(removed, g+" -> "+list[j].Name)
			} else {
				keep = append(keep, g)
			}
		}
		list[j].Folders = keep
	}
	return removed, Save(p, list)
}

// SetDefaults sets the account's default model/effort: "=" or "" keeps a value, "-" clears it.
// SetSeparate turns sharing off (on=true) or back on for a Claude account other than main.
func SetSeparate(p paths.Paths, name string, on bool) error {
	list, err := Load(p)
	if err != nil {
		return err
	}
	i, err := find(list, name)
	if err != nil {
		return err
	}
	switch {
	case list[i].Agent != "claude":
		return fmt.Errorf("%s is a %s account; only Claude accounts share files", name, list[i].Agent)
	case list[i].Dir == "" || Norm(list[i].Dir) == Norm(p.ClaudeMain):
		return fmt.Errorf("%s holds the shared files; mark the other accounts separate instead", name)
	}
	list[i].Separate = on
	return Save(p, list)
}

func SetDefaults(p paths.Paths, name, model, effort string) error {
	list, err := Load(p)
	if err != nil {
		return err
	}
	i, err := find(list, name)
	if err != nil {
		return err
	}
	switch {
	case model == "-":
		list[i].Model = ""
	case model != "" && model != "=":
		if !reModel.MatchString(model) {
			return fmt.Errorf("Use a model name like opus or claude-opus-5-5 (no spaces).")
		}
		list[i].Model = model
	}
	switch {
	case effort == "-":
		list[i].Effort = ""
	case effort != "" && effort != "=":
		ok := false
		for _, e := range efforts {
			ok = ok || e == effort
		}
		if !ok {
			return fmt.Errorf("Effort must be one of: %s.", strings.Join(efforts, ", "))
		}
		list[i].Effort = effort
	}
	return Save(p, list)
}

// FolderAccount: the account whose folder rule covers cwd most specifically (longest rule).
func FolderAccount(list []Account, cwd string) (Account, bool) {
	best, n := Account{}, -1
	for _, a := range list {
		for _, f := range a.Folders {
			if f != "" && Under(cwd, f) && len(f) > n {
				best, n = a, len(f)
			}
		}
	}
	return best, n >= 0
}

func lastFile(p paths.Paths) string { return filepath.Join(p.BatonHome, "last.txt") }

// ReadLast is the account used last (empty if none).
func ReadLast(p paths.Paths) string {
	b, err := fsx.ReadFile(lastFile(p))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(string(b), "\xEF\xBB\xBF"))
}

// WriteLast remembers the account used last.
func WriteLast(p paths.Paths, name string) error {
	return fsx.WriteAtomic(lastFile(p), []byte(name+"\n"))
}
