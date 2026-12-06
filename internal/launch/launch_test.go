package launch

import (
	"strings"
	"testing"

	"github.com/Onethybeing/baton/internal/accounts"
)

func j(a []string) string { return strings.Join(a, "|") }

func TestWithDefaultsTypedWins(t *testing.T) {
	acc := accounts.Account{Model: "opus", Effort: "high"}
	if got := j(WithDefaults(acc, []string{"", "fix it"})); got != "--model|opus|--effort|high|fix it" {
		t.Fatalf("got %s", got)
	}
	if got := j(WithDefaults(acc, []string{"--model=sonnet", "--effort", "low"})); got != "--model=sonnet|--effort|low" {
		t.Fatalf("typed flags must win: %s", got)
	}
}

func TestStripSession(t *testing.T) {
	in := []string{"--model", "opus", "-c", "--resume", "abc", "--session-id", "x", "--fork-session", "-r", "--verbose"}
	if got := j(StripSession(in)); got != "--model|opus|--verbose" {
		t.Fatalf("got %s", got)
	}
	if !HasSessionArg([]string{"--model", "x", "--continue"}) || HasSessionArg([]string{"--model", "opus"}) {
		t.Fatal("HasSessionArg wrong")
	}
}

func TestStripPromptKeepsFlagValues(t *testing.T) {
	cases := map[string]string{
		"--model|opus|fix the bug": "--model|opus",
		"--model|opus":             "--model|opus",
		"fix it":                   "",
		"--verbose":                "--verbose",
		"-n|name":                  "-n|name",
	}
	for in, want := range cases {
		if got := j(StripPrompt(strings.Split(in, "|"))); got != want {
			t.Errorf("StripPrompt(%s) = %s, want %s", in, got, want)
		}
	}
}

// ---- switch loop with a scripted menu and a recording runner

type fakeUI struct {
	accounts  []accounts.Account // returned by PickAccount / PickNext in order
	chats     []ChatChoice       // returned by PickChat in order
	agentMode []string           // returned by PickAgentChat in order
	pass      []bool             // answers to PassBaton
	passes    []string           // Passing calls
	other     []accounts.Account // returned by PickOtherChat (with chat id "S-other")
	log       []string
}

func (u *fakeUI) PickOtherChat(acc accounts.Account) (accounts.Account, string, bool) {
	src := u.other[0]
	u.other = u.other[1:]
	if src.Name == "" { // nothing to pick (or Esc)
		u.log = append(u.log, "other:none")
		return src, "", false
	}
	u.log = append(u.log, "other:"+src.Name)
	return src, "S-other", true
}

func (u *fakeUI) PickAccount(title, preselect string, folderRule bool) (accounts.Account, bool) {
	a := u.accounts[0]
	u.accounts = u.accounts[1:]
	u.log = append(u.log, "account:"+title)
	return a, true
}
func (u *fakeUI) PickNext(cur accounts.Account) (accounts.Account, bool) {
	return u.PickAccount("next", "", false)
}
func (u *fakeUI) PickChat(continueID string, guess bool, from string) (ChatChoice, bool) {
	c := u.chats[0]
	u.chats = u.chats[1:]
	u.log = append(u.log, "chat:"+continueID+":"+from)
	return c, true
}
func (u *fakeUI) PickAgentChat(acc accounts.Account, from string) (string, bool) {
	m := u.agentMode[0]
	u.agentMode = u.agentMode[1:]
	u.log = append(u.log, "agentchat:"+from)
	return m, true
}
func (u *fakeUI) PassBaton() bool {
	p := u.pass[0]
	u.pass = u.pass[1:]
	return p
}
func (u *fakeUI) Note(s string) { u.log = append(u.log, "note:"+s) }

func (u *fakeUI) Passing(from, to accounts.Account) {
	u.passes = append(u.passes, from.Name+">"+to.Name)
}

type fakeRunner struct {
	used []string
	log  []string
}

func (r *fakeRunner) Claude(acc accounts.Account, args []string, runID string) {
	r.log = append(r.log, "claude:"+acc.Name+":"+j(args))
}
func (r *fakeRunner) Agent(acc accounts.Account, mode, prompt string) {
	r.log = append(r.log, "agent:"+acc.Name+":"+mode+":"+prompt)
}
func (r *fakeRunner) UsedChat(runID string, startedMs int64, chosen string) (string, bool) {
	if len(r.used) == 0 {
		return chosen, false
	}
	id := r.used[0]
	r.used = r.used[1:]
	return id, false
}
func (r *fakeRunner) Handoff(prev accounts.Account, usedID string) string {
	r.log = append(r.log, "handoff:"+prev.Name+":"+usedID)
	return "READ NOTES"
}

var (
	main_ = accounts.Account{Name: "main", Agent: "claude"}
	work  = accounts.Account{Name: "work", Dir: "W", Agent: "claude"}
	cx    = accounts.Account{Name: "cx", Agent: "codex"}
)

func TestLoopClaudeToClaudeKeepsID(t *testing.T) {
	ui := &fakeUI{accounts: []accounts.Account{main_, work},
		chats: []ChatChoice{{Args: []string{"--session-id", "N1"}, ID: "N1", Mode: "new"}, {Args: []string{"--resume", "S1"}, ID: "S1", Mode: "resume"}},
		pass:  []bool{true, false}}
	r := &fakeRunner{used: []string{"S1"}}
	Loop(ui, r, []string{"--model", "opus", "fix bug"}, "main")
	want := []string{"claude:main:--model|opus|fix bug|--session-id|N1", "claude:work:--model|opus|--resume|S1"}
	if j(r.log) != j(want) {
		t.Fatalf("runs %q", r.log)
	}
	if j(ui.passes) != "main>work" {
		t.Fatalf("handoff animation: %q", ui.passes)
	}
	if ui.log[3] != "chat:S1:" { // [account, chat, account:next, chat]
		t.Fatalf("switch menu not offered the used chat: %q", ui.log)
	}
}

func TestLoopUserSessionFlagsSkipMenu(t *testing.T) {
	ui := &fakeUI{accounts: []accounts.Account{main_}, pass: []bool{false}}
	r := &fakeRunner{}
	Loop(ui, r, []string{"-c"}, "")
	if j(r.log) != "claude:main:-c" || len(ui.log) != 1 {
		t.Fatalf("runs %q ui %q", r.log, ui.log)
	}
}

func TestLoopClaudeToCodexHandoffNoClaudeFlags(t *testing.T) {
	ui := &fakeUI{accounts: []accounts.Account{main_, cx, work},
		chats:     []ChatChoice{{Args: []string{"--session-id", "N2"}, ID: "N2", Mode: "handoff"}},
		agentMode: []string{"handoff"}, pass: []bool{true, true, false}}
	r := &fakeRunner{used: []string{"S9"}}
	Loop(ui, r, []string{"-c", "--model", "opus"}, "")
	want := []string{
		"claude:main:-c|--model|opus",
		"handoff:main:S9", "agent:cx:new:READ NOTES",
		"handoff:cx:", "claude:work:--session-id|N2|READ NOTES",
	}
	if j(r.log) != j(want) {
		t.Fatalf("runs:\n%s\nwant:\n%s", strings.Join(r.log, "\n"), strings.Join(want, "\n"))
	}
	for _, l := range ui.log {
		if strings.HasPrefix(l, "note:") {
			t.Fatalf("note shown after the first launch: %s", l)
		}
	}
}

func TestLoopStartOnAgentNotesClaudeFlags(t *testing.T) {
	ui := &fakeUI{accounts: []accounts.Account{cx}, agentMode: []string{"last"}, pass: []bool{false}}
	r := &fakeRunner{}
	Loop(ui, r, []string{"--model", "opus"}, "")
	if j(r.log) != "agent:cx:last:" || !strings.Contains(j(ui.log), "note:Note: '--model opus' are Claude flags, not passed to codex.") {
		t.Fatalf("runs %q ui %q", r.log, ui.log)
	}
}

func TestNewChatChoice(t *testing.T) {
	c := NewChat("new", "")
	if c.Mode != "new" || len(c.Args) != 2 || c.Args[0] != "--session-id" || len(c.ID) != 36 || c.Args[1] != c.ID {
		t.Fatalf("%+v", c)
	}
	if r := NewChat("resume", "abc"); j(r.Args) != "--resume|abc" || r.ID != "abc" {
		t.Fatalf("%+v", r)
	}
	if p := NewChat("picker", ""); j(p.Args) != "--resume" || p.ID != "" {
		t.Fatalf("%+v", p)
	}
}

func TestLoopSeparateAccountGetsHandoff(t *testing.T) {
	sep := work
	sep.Separate = true // its chats are not shared, so the same chat cannot continue there
	ui := &fakeUI{accounts: []accounts.Account{main_, sep},
		chats: []ChatChoice{{Args: []string{"--session-id", "N1"}, ID: "N1", Mode: "new"}, {Mode: "handoff"}},
		pass:  []bool{true, false}}
	r := &fakeRunner{used: []string{"S1"}}
	Loop(ui, r, []string{"--model", "opus"}, "main")
	if !strings.Contains(j(r.log), "handoff:main:S1") || ui.log[3] != "chat::claude (main)" || !strings.Contains(r.log[len(r.log)-1], "claude:work:--model|opus") {
		t.Fatalf("runs %q ui %q", r.log, ui.log)
	}
}

func TestStartFromAnotherToolsChat(t *testing.T) {
	cx := accounts.Account{Name: "cx", Agent: "codex"}
	ui := &fakeUI{accounts: []accounts.Account{cx}, agentMode: []string{"other"}, other: []accounts.Account{main_}, pass: []bool{false}}
	r := &fakeRunner{}
	Loop(ui, r, nil, "cx")
	if j(r.log) != j([]string{"handoff:main:S-other", "agent:cx:new:READ NOTES"}) {
		t.Fatalf("codex should start on a handoff from main's chat: %q", r.log)
	}
	ui = &fakeUI{accounts: []accounts.Account{main_}, chats: []ChatChoice{{Mode: "other"}}, other: []accounts.Account{cx}, pass: []bool{false}}
	r = &fakeRunner{used: []string{"N9"}}
	Loop(ui, r, []string{"--model", "opus"}, "main")
	if len(r.log) != 2 || r.log[0] != "handoff:cx:S-other" || !strings.Contains(r.log[1], "claude:main:--model|opus|--session-id|") || !strings.HasSuffix(r.log[1], "|READ NOTES") {
		t.Fatalf("Claude should start a new chat on a handoff from codex: %q", r.log)
	}
}

func TestEmptyOtherPickerGoesBackToTheMenu(t *testing.T) {
	ui := &fakeUI{accounts: []accounts.Account{main_}, chats: []ChatChoice{{Mode: "other"}, {Args: []string{"--session-id", "N1"}, ID: "N1", Mode: "new"}},
		other: []accounts.Account{{}}, pass: []bool{false}}
	r := &fakeRunner{used: []string{"N1"}}
	Loop(ui, r, nil, "main")
	if j(r.log) != j([]string{"claude:main:--session-id|N1"}) || !strings.Contains(j(ui.log), "other:none") {
		t.Fatalf("should return to the chat menu and start the new chat: runs %q ui %q", r.log, ui.log)
	}
}

func TestTypedPromptJoinsTheHandoffPrompt(t *testing.T) {
	cx := accounts.Account{Name: "cx", Agent: "codex"}
	ui := &fakeUI{accounts: []accounts.Account{main_}, chats: []ChatChoice{{Mode: "other"}}, other: []accounts.Account{cx}, pass: []bool{false}}
	r := &fakeRunner{used: []string{"N9"}}
	Loop(ui, r, []string{"--model", "opus", "add tests"}, "main")
	run := r.log[len(r.log)-1]
	if strings.Count(run, "add tests") != 1 || !strings.HasSuffix(run, "|READ NOTES Then: add tests") || !strings.Contains(run, "--model|opus|--session-id|") {
		t.Fatalf("one prompt, with the typed request after the handoff: %q", run)
	}
}
