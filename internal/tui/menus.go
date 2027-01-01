package tui

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/claude"
	"github.com/Onethybeing/baton/internal/launch"
	"github.com/Onethybeing/baton/internal/mascot"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/share"
	"github.com/Onethybeing/baton/internal/spin"
)

const (
	cyan   = "6"
	gray   = "8"
	green  = "2"
	yellow = "3"
	red    = "1"
)

// App is baton's menus; it implements launch.UI.
type App struct {
	T         Term
	P         paths.Paths
	Cwd       string
	Installed func() []string // agents on PATH, "claude" first
	Now       func() time.Time
	cur       accounts.Account // last account picked
}

var _ launch.UI = (*App)(nil)

func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func (a *App) ago(ms int64) string {
	m := int64(math.RoundToEven(float64(a.Now().UnixMilli()-ms) / 60000)) // [Math]::Round rounds half to even
	switch {
	case m < 1:
		return "just now"
	case m < 60:
		return fmt.Sprintf("%dm ago", m)
	case m < 1440:
		return fmt.Sprintf("%dh ago", m/60)
	}
	return fmt.Sprintf("%dd ago", m/1440)
}

func (a *App) labels(list []accounts.Account, rule string) []string {
	out := make([]string, len(list))
	w := 0
	for i, acc := range list {
		out[i] = accounts.Label(a.P, acc, "")
		w = max(w, len([]rune(out[i])))
	}
	for i, acc := range list {
		if text, color := a.usage(acc); text != "" { // a column after the longest label
			out[i] += strings.Repeat(" ", w-len([]rune(out[i]))) + "  " + lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(text)
		}
		if rule != "" && acc.Name == rule {
			out[i] += "  <- this folder"
		}
	}
	return out
}

// passed: a reset time (Unix seconds; 0 = unknown) is before now.
func passed(sec float64, now time.Time) bool { return sec != 0 && sec*1000 <= float64(now.UnixMilli()) }

// used5h: the account's 5h usage in % from its last snapshot (0 once the window has reset).
func (a *App) used5h(acc accounts.Account, now time.Time) (claude.Snapshot, float64, bool) {
	if acc.Agent != "claude" {
		return claude.Snapshot{}, 0, false
	}
	s, ok := claude.ReadSnapshot(a.P, acc.Name)
	if !ok || s.FiveHour == nil || s.FiveHour.UsedPercentage == nil || *s.FiveHour.UsedPercentage < 0 {
		return s, 0, false
	}
	if passed(s.FiveHour.ResetsAt, now) {
		return s, 0, true
	}
	return s, *s.FiveHour.UsedPercentage, true
}

// usage: a 5h bar for the account menu and its color; "" for other agents or without data.
// Data over an hour old is gray and says its age, so it never passes for current.
func (a *App) usage(acc accounts.Account) (string, string) {
	now := a.Now() // one reading, so the bar and its label agree at a reset
	s, used, ok := a.used5h(acc, now)
	if !ok {
		return "", ""
	}
	w := s.FiveHour
	pct := int(math.Round(math.Min(used, 100)))
	full := int(math.Round(float64(pct) / 100 * 6))
	bar := fmt.Sprintf("%s%s %3d%%", strings.Repeat("█", full), strings.Repeat("░", 6-full), pct)
	if passed(w.ResetsAt, now) {
		return bar + "  reset", green
	}
	tail := ""
	if w.ResetsAt != 0 {
		tail = "  resets in " + claude.Until(w.ResetsAt, now)
	}
	if now.UnixMilli()-s.UpdatedAt > time.Hour.Milliseconds() {
		return bar + tail + ", data from " + a.ago(s.UpdatedAt), gray
	}
	if p, found := claude.Predict(claude.ReadHistory(a.P, acc.Name), "5h", w.UsedPercentage, w.ResetsAt, now); found {
		tail = "  limit in " + claude.Until(float64(now.Add(p.ToLimit).Unix()), now) // found only when it comes before the reset
	}
	switch {
	case pct >= 80:
		return bar + tail, red
	case pct >= 50:
		return bar + tail, yellow
	}
	return bar + tail, green
}

func (a *App) load() []accounts.Account {
	list, err := accounts.Load(a.P)
	if err != nil {
		a.T.Print(red, "  "+err.Error())
	}
	return list
}

// PickAccount: the account menu ("+ add account", M = manage). useFolderRule: a folder rule for the
// current folder beats preselect (the account used last).
// PickAccount: the account menu; the chosen account decides which chats PickChat lists.
func (a *App) PickAccount(title, preselect string, useFolderRule bool) (accounts.Account, bool) {
	acc, ok := a.pickAccount(title, preselect, useFolderRule)
	if ok {
		a.cur = acc
	}
	return acc, ok
}

func (a *App) pickAccount(title, preselect string, useFolderRule bool) (accounts.Account, bool) {
	for {
		list := a.load()
		rule := ""
		if r, ok := accounts.FolderAccount(list, a.Cwd); ok {
			rule = r.Name
		}
		pre := preselect
		if useFolderRule && rule != "" {
			pre = rule
		}
		sel := 0
		for i, acc := range list {
			if acc.Name == pre {
				sel = i
			}
		}
		i, k := a.T.Menu(title, append(a.labels(list, rule), "+ add account"), sel, ", M = manage accounts", "M")
		switch {
		case k == 'M':
			if acc, ok := a.Manage(); ok {
				return acc, true
			}
		case i < 0:
			return accounts.Account{}, false
		case i == len(list):
			if acc, ok := a.AddFlow(); ok {
				return acc, true
			}
		default:
			return list[i], true
		}
	}
}

// PickNext: "Pass the baton to", preselecting the other Claude account with the most 5h headroom
// (without usage data: the first other account).
func (a *App) PickNext(cur accounts.Account) (accounts.Account, bool) {
	other, best, now := "", 101.0, a.Now()
	for _, acc := range a.load() {
		if acc.Name == cur.Name {
			continue
		}
		if _, used, ok := a.used5h(acc, now); ok && used < best {
			other, best = acc.Name, used
		} else if other == "" {
			other = acc.Name
		}
	}
	return a.PickAccount("Pass the baton to", other, false)
}

// PickChat: the Claude chat menu. continueID (the chat just used) is offered first after a switch;
// guess: that id was worked out from file times; handoffFrom: offer a handoff from another tool.
func (a *App) PickChat(continueID string, guess bool, handoffFrom string) (launch.ChatChoice, bool) {
	chats := claude.RecentChats(share.ChatPaths(a.P, a.cur), a.Cwd, 7, 0)
	type act struct{ mode, id string }
	var items []string
	var acts []act
	if handoffFrom != "" {
		items, acts = append(items, "Continue with handoff from "+handoffFrom+" (new chat)"), append(acts, act{"handoff", ""})
	}
	for _, c := range chats {
		if continueID != "" && c.ID == continueID {
			g := ""
			if guess {
				g = " (best guess)"
			}
			items, acts = append(items, "Continue this chat"+g+":  "+short(c.Title, 60)), append(acts, act{"resume", c.ID})
			break
		}
	}
	items, acts = append(items, "New chat"), append(acts, act{"new", ""})
	for _, c := range chats {
		if c.ID == continueID {
			continue
		}
		active := ""
		if a.Now().UnixMilli()-c.MTime < 120000 {
			active = "  (active now?)"
		}
		items = append(items, fmt.Sprintf("%-50s %s%s", short(c.Title, 48), a.ago(c.MTime), active))
		acts = append(acts, act{"resume", c.ID})
	}
	if handoffFrom == "" && len(a.load()) > 1 {
		items, acts = append(items, otherItem), append(acts, act{"other", ""})
	}
	items, acts = append(items, "Older chats... (Claude's full list)"), append(acts, act{"picker", ""})
	i, _ := a.T.Menu("Chat  ("+a.Cwd+")", items, 0, "", "")
	if i < 0 || i >= len(acts) {
		return launch.ChatChoice{}, false
	}
	if acts[i].mode == "other" {
		return launch.ChatChoice{Mode: "other"}, true
	}
	return launch.NewChat(acts[i].mode, acts[i].id), true
}

const otherItem = "Continue a chat from another tool..."

type otherChat struct {
	acc   accounts.Account
	id    string
	title string
	mtime int64
}

// otherChats: the newest chats in this folder from every account and tool except acc's own (Claude
// accounts that share acc's history are acc's own chats), newest first.
func (a *App) otherChats(acc accounts.Account) []otherChat {
	var out []otherChat
	own := share.ChatPaths(a.P, acc).ClaudeMain
	seen := map[string]bool{}
	for _, o := range a.load() {
		if o.Name == acc.Name {
			continue
		}
		if o.Agent == "claude" {
			root := accounts.Norm(share.ChatPaths(a.P, o).ClaudeMain)
			if (acc.Agent == "claude" && root == accounts.Norm(own)) || seen[root] {
				continue
			}
			seen[root] = true
			for _, c := range claude.RecentChats(share.ChatPaths(a.P, o), a.Cwd, 3, 0) {
				out = append(out, otherChat{o, c.ID, c.Title, c.MTime})
			}
			continue
		}
		home := o.Dir
		if home == "" {
			home = agents.DefaultHome(o.Agent, a.P.UserHome)
		}
		if c, ok := agents.LastChat(o.Agent, home, a.Cwd); ok {
			title := c.Title
			if title == "" && len(c.Asks) > 0 {
				title = c.Asks[len(c.Asks)-1]
			}
			out = append(out, otherChat{o, c.ID, title, c.MTime})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].mtime > out[j].mtime })
	return out
}

// PickOtherChat: pick a chat of another account or tool in this folder to continue with a handoff.
func (a *App) PickOtherChat(acc accounts.Account) (accounts.Account, string, bool) {
	stop := spin.Start("Reading the other tools' chats")
	chats := a.otherChats(acc)
	stop()
	if len(chats) == 0 {
		a.T.Print(yellow, "  No chats from other accounts or tools in this folder.")
		return accounts.Account{}, "", false
	}
	var items []string
	for _, c := range chats {
		title := strings.Join(strings.Fields(c.title), " ") // requests can span lines; a menu row cannot
		items = append(items, fmt.Sprintf("%-22s %-44s %s", short(c.acc.Agent+" ("+c.acc.Name+")", 22), short(or(title, "(untitled)"), 44), a.ago(c.mtime)))
	}
	i, _ := a.T.Menu("Continue a chat from another tool  ("+a.Cwd+")", items, 0, "", "")
	if i < 0 || i >= len(chats) {
		return accounts.Account{}, "", false
	}
	return chats[i].acc, chats[i].id, true
}

// PickAgentChat: the chat menu for Codex / Copilot. Returns new | last | pick | handoff.
func (a *App) PickAgentChat(acc accounts.Account, handoffFrom string) (string, bool) {
	var items, modes []string
	if handoffFrom != "" {
		items, modes = append(items, "Continue with handoff from "+handoffFrom), append(modes, "handoff")
	}
	pick := "Pick from " + acc.Agent + "'s list"
	switch acc.Agent { // no command-line chat picker: pick inside the tool
	case "gemini":
		pick += " (then type /resume)"
	case "opencode":
		pick += " (then pick in OpenCode's session list)"
	}
	items = append(items, "New chat", "Continue last "+acc.Agent+" chat", pick)
	modes = append(modes, "new", "last", "pick")
	if handoffFrom == "" && len(a.load()) > 1 {
		items, modes = append(items, otherItem), append(modes, "other")
	}
	i, _ := a.T.Menu(acc.Agent+" chat  ("+a.Cwd+")", items, 0, "", "")
	if i < 0 || i >= len(modes) {
		return "", false
	}
	return modes[i], true
}

// PassBaton: [S] switch account or agent, anything else quits.
// Passing plays the relay handoff from one account to the next.
func (a *App) Passing(from, to accounts.Account) { mascot.Pass(from.Name, to.Name) }

func (a *App) PassBaton() bool {
	a.T.Print("", "")
	a.T.Print(cyan, " [S] pass the baton (switch account or agent)   [Enter] quit")
	k := a.T.Key()
	return k == 's' || k == 'S'
}

// Note prints a side remark.
func (a *App) Note(msg string) { a.T.Print(yellow, "  "+msg) }

// ---- manage

var manageItems = []string{"Add account", "Rename account", "Delete account", "Use an account for this folder",
	"Remove this folder's rule", "Default model / effort", "Remove a shared MCP server", "Back"}

// Manage is the M menu; returns a newly added account (to start it right away).
func (a *App) Manage() (accounts.Account, bool) {
	for {
		i, _ := a.T.Menu("Manage accounts", manageItems, 0, "", "")
		switch i {
		case 0:
			if acc, ok := a.AddFlow(); ok {
				return acc, true
			}
		case 1:
			a.rename()
		case 2:
			a.remove()
		case 3:
			a.bindFolder()
		case 4:
			a.unbindFolder()
		case 5:
			a.defaults()
		case 6:
			a.removeMCP()
		default:
			return accounts.Account{}, false
		}
	}
}

func (a *App) readNewName(prompt string, list []accounts.Account, except string) string {
	for {
		raw := a.T.Prompt(" " + prompt + " (letters, numbers, - or _; empty = cancel)")
		if strings.TrimSpace(raw) == "" {
			return ""
		}
		name := accounts.SafeName(raw)
		if name == "" {
			a.T.Print(red, "  Use letters or numbers.")
			continue
		}
		taken := false
		for _, acc := range list {
			taken = taken || (name != except && strings.EqualFold(acc.Name, name))
		}
		if taken {
			a.T.Print(red, fmt.Sprintf("  '%s' already exists.", name))
			continue
		}
		return name
	}
}

// AddFlow asks for a name and (if several are installed) the agent, then creates the account.
func (a *App) AddFlow() (accounts.Account, bool) {
	list := a.load()
	name := a.readNewName("New account name", list, "")
	if name == "" {
		return accounts.Account{}, false
	}
	agent := "claude"
	if inst := a.Installed(); len(inst) > 1 {
		k, _ := a.T.Menu(fmt.Sprintf("Which coding agent is '%s' for?", name), inst, 0, "", "")
		if k < 0 || k >= len(inst) {
			return accounts.Account{}, false
		}
		agent = inst[k]
	}
	acc, err := accounts.Add(a.P, name, agent)
	if err != nil {
		a.T.Print(red, "  "+err.Error())
		return accounts.Account{}, false
	}
	if agent == "claude" {
		if _, err := share.Sync(a.P, acc.Dir); err != nil {
			a.T.Print(red, "  Could not link shared folders: "+err.Error())
		}
	}
	a.T.Print(green, fmt.Sprintf("  Added '%s'.", name))
	return acc, true
}

func (a *App) pick(title string) (accounts.Account, []accounts.Account, bool) {
	list := a.load()
	i, _ := a.T.Menu(title, a.labels(list, ""), 0, "", "")
	if i < 0 || i >= len(list) {
		return accounts.Account{}, list, false
	}
	return list[i], list, true
}

func (a *App) rename() {
	acc, list, ok := a.pick("Rename which account?")
	if !ok {
		return
	}
	newName := a.readNewName(fmt.Sprintf("New name for '%s'", acc.Name), list, acc.Name)
	if newName == "" || newName == acc.Name {
		return
	}
	if err := accounts.Rename(a.P, acc.Name, newName); err != nil {
		a.T.Print(red, "  "+err.Error())
		return
	}
	if old := claude.SnapshotFile(a.P, acc.Name); fileExists(old) {
		os.Rename(old, claude.SnapshotFile(a.P, newName))
	}
	if accounts.ReadLast(a.P) == acc.Name {
		accounts.WriteLast(a.P, newName)
	}
	a.T.Print(green, fmt.Sprintf("  Renamed '%s' to '%s' (login and folder unchanged).", acc.Name, newName))
}

var reYes = regexp.MustCompile(`(?i)^(y|yes)$`)

func (a *App) remove() {
	acc, _, ok := a.pick("Delete which account?")
	if !ok {
		return
	}
	if acc.Dir == "" && acc.Agent == "claude" {
		a.T.Print(yellow, fmt.Sprintf("  '%s' is the main account (~/.claude) and can't be deleted. You can rename it.", acc.Name))
		return
	}
	if !reYes.MatchString(strings.TrimSpace(a.T.Prompt(fmt.Sprintf(" Delete '%s' and log it out on this PC? Shared history/memory are kept. (y/N)", acc.Name)))) {
		return
	}
	kept, toDelete, err := accounts.Remove(a.P, acc.Name)
	if err != nil {
		a.T.Print(red, "  "+err.Error())
		return
	}
	if kept != "" {
		a.T.Print(yellow, fmt.Sprintf("  Kept %s: it is %s's own folder.", kept, acc.Agent))
	} else if err := share.RemoveAccountDir(a.P, toDelete); err != nil {
		a.T.Print(red, "  "+err.Error())
	}
	os.Remove(claude.SnapshotFile(a.P, acc.Name))
	a.T.Print(green, fmt.Sprintf("  Deleted '%s'.", acc.Name))
}

func (a *App) bindFolder() {
	acc, _, ok := a.pick(fmt.Sprintf("Which account should %s use?", a.Cwd))
	if !ok {
		return
	}
	if err := accounts.Bind(a.P, acc.Name, a.Cwd); err != nil {
		a.T.Print(red, "  "+err.Error())
		return
	}
	a.T.Print(green, fmt.Sprintf("  %s (and its subfolders) will pick '%s' first.", a.Cwd, acc.Name))
}

func (a *App) unbindFolder() {
	removed, err := accounts.Unbind(a.P, a.Cwd)
	if err != nil {
		a.T.Print(red, "  "+err.Error())
		return
	}
	if len(removed) == 0 {
		a.T.Print(yellow, "  No folder rule applies here.")
		return
	}
	for _, r := range removed {
		a.T.Print(green, "  Removed rule: "+r)
	}
}

var (
	reModel = regexp.MustCompile(`^[A-Za-z0-9._\[\]-]+$`)
	levels  = []string{"none", "low", "medium", "high", "xhigh", "max"}
)

func (a *App) defaults() {
	acc, _, ok := a.pick("Default model / effort for which account?")
	if !ok {
		return
	}
	model, effort := acc.Model, acc.Effort
	cur := model
	if cur == "" {
		cur = "none"
	}
	for {
		m := strings.TrimSpace(a.T.Prompt(fmt.Sprintf(" Default model for '%s' (opus, sonnet, fable, haiku or a model id; '-' = none; Enter = keep '%s')", acc.Name, cur)))
		if m == "" {
			break
		}
		if m == "-" {
			model = ""
			break
		}
		if reModel.MatchString(m) {
			model = m
			break
		}
		a.T.Print(red, "  Use a model name like opus or claude-opus-5-5 (no spaces).")
	}
	sel := 0
	for i, l := range levels {
		if l == effort {
			sel = i
		}
	}
	if e, _ := a.T.Menu(fmt.Sprintf("Default effort for '%s'", acc.Name), levels, sel, "", ""); e >= 0 && e < len(levels) {
		effort = ""
		if e > 0 {
			effort = levels[e]
		}
	}
	or := func(s, d string) string {
		if s == "" {
			return d
		}
		return s
	}
	if err := accounts.SetDefaults(a.P, acc.Name, or(model, "-"), or(effort, "-")); err != nil {
		a.T.Print(red, "  "+err.Error())
		return
	}
	a.T.Print(green, fmt.Sprintf("  '%s' starts with model=%s, effort=%s (flags you type still win).", acc.Name, or(model, "default"), or(effort, "default")))
}

func (a *App) removeMCP() {
	lines := claude.ListMCP(a.P)
	if len(lines) == 0 || strings.HasPrefix(lines[0], "No user-level") {
		a.T.Print(yellow, "  No shared MCP servers.")
		return
	}
	i, _ := a.T.Menu("Remove which MCP server from ALL accounts?", lines, 0, "", "")
	if i < 0 || i >= len(lines) {
		return
	}
	name := strings.SplitN(lines[i], "  (", 2)[0]
	if !reYes.MatchString(strings.TrimSpace(a.T.Prompt(fmt.Sprintf(" Remove MCP server '%s' from every account? (y/N)", name)))) {
		return
	}
	if _, err := claude.RemoveMCP(a.P, name); err != nil {
		a.T.Print(red, "  "+err.Error())
		return
	}
	a.T.Print(green, fmt.Sprintf("  Removed MCP server '%s' from all accounts.", name))
}

func fileExists(f string) bool { _, err := os.Stat(f); return err == nil }

func or(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
