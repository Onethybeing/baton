package launch

import (
	"fmt"
	"strings"
	"time"

	"github.com/Onethybeing/baton/internal/accounts"
)

// UI is what the loop asks the person (the menus in internal/tui implement it).
type UI interface {
	PickAccount(title, preselect string, useFolderRule bool) (accounts.Account, bool)
	PickNext(current accounts.Account) (accounts.Account, bool) // "Pass the baton to"
	PickChat(continueID string, guess bool, handoffFrom string) (ChatChoice, bool)
	PickAgentChat(acc accounts.Account, handoffFrom string) (mode string, ok bool)
	// PickOtherChat: after "Continue a chat from another tool" (mode "other"), the source chat
	PickOtherChat(acc accounts.Account) (src accounts.Account, chatID string, ok bool)
	PassBaton() bool                   // [S] pass the baton / [Enter] quit
	Passing(from, to accounts.Account) // the handoff animation
	Note(msg string)
}

// Runner starts the tools (Real in run.go; tests use a recorder).
type Runner interface {
	Claude(acc accounts.Account, args []string, runID string)
	Agent(acc accounts.Account, mode, prompt string)
	// UsedChat: which chat the run used: 1) the id the status line reported for runID, 2) the id baton
	// chose, 3) a guess (the chat in this folder that changed since startedMs).
	UsedChat(runID string, startedMs int64, chosenID string) (id string, guess bool)
	Handoff(prev accounts.Account, usedID string) (prompt string)
}

// Loop picks an account and a chat, starts it, and on [S] passes the baton: Claude to Claude
// continues the same chat by id; any other switch hands over with a notes file.
func Loop(ui UI, r Runner, userArgs []string, last string) {
	acc, ok := ui.PickAccount("Claude account", last, true)
	if !ok {
		return
	}
	userArgs = nonEmpty(userArgs)
	baseArgs := StripSession(userArgs)
	switchArgs := StripPrompt(baseArgs) // a typed prompt is sent on the first launch only
	var chat ChatChoice
	var launchArgs []string
	handoffPrompt, first := "", true
	for { // the start choice; back here when "another tool's chat" finds nothing or is cancelled
		switch {
		case acc.Agent != "claude":
			mode, ok := ui.PickAgentChat(acc, "")
			if !ok {
				return
			}
			chat = ChatChoice{Mode: mode}
		case HasSessionArg(userArgs): // e.g. baton -c / baton --resume: no chat menu
			chat = ChatChoice{Args: userArgs, Mode: "user"}
			launchArgs = userArgs
		default:
			if chat, ok = ui.PickChat("", false, ""); !ok {
				return
			}
			launchArgs = append(append([]string{}, baseArgs...), chat.Args...)
		}
		if chat.Mode != "other" {
			break
		}
		src, id, ok := ui.PickOtherChat(acc) // start on another tool's chat: hand it over like a switch would
		if !ok {
			continue
		}
		handoffPrompt = r.Handoff(src, id)
		if acc.Agent == "claude" {
			if len(switchArgs) < len(baseArgs) { // a typed prompt: one prompt for Claude, after the handoff
				handoffPrompt += " Then: " + baseArgs[len(baseArgs)-1]
			}
			chat = NewChat("handoff", "")
			launchArgs = append(append([]string{}, switchArgs...), chat.Args...)
		} else {
			chat = ChatChoice{Mode: "handoff"}
		}
		break
	}
	for {
		usedID, guess := "", false
		if acc.Agent == "claude" {
			started := time.Now().UnixMilli()
			runID := strings.ReplaceAll(UUID(), "-", "")
			runArgs := append([]string{}, launchArgs...)
			if chat.Mode == "handoff" {
				runArgs = append(runArgs, handoffPrompt)
			}
			r.Claude(acc, runArgs, runID)
			usedID, guess = r.UsedChat(runID, started, chat.ID)
		} else {
			mode, prompt := chat.Mode, ""
			if mode == "handoff" {
				mode, prompt = "new", handoffPrompt
			}
			// Flags typed after 'baton' are Claude flags: never pass them to another tool.
			if first && len(userArgs) > 0 {
				ui.Note(fmt.Sprintf("Note: '%s' are Claude flags, not passed to %s.", strings.Join(userArgs, " "), acc.Agent))
			}
			r.Agent(acc, mode, prompt)
		}
		first = false
		if !ui.PassBaton() {
			return
		}
		prev := acc
		if acc, ok = ui.PickNext(prev); !ok {
			return
		}
		ui.Passing(prev, acc)
		shared := prev.Name == acc.Name || !prev.Separate && !acc.Separate // a separate account keeps its chats to itself
		if prev.Agent == "claude" && acc.Agent == "claude" && shared {
			if chat, ok = ui.PickChat(usedID, guess, ""); !ok { // same chat continues by its id
				return
			}
			launchArgs = append(append([]string{}, switchArgs...), chat.Args...)
			continue
		}
		// Different tool (or a tool without shared history): hand over with a notes file.
		from := fmt.Sprintf("%s (%s)", prev.Agent, prev.Name)
		handoffPrompt = r.Handoff(prev, usedID)
		if acc.Agent == "claude" {
			if chat, ok = ui.PickChat("", false, from); !ok {
				return
			}
			launchArgs = append([]string{}, chat.Args...)
			if prev.Agent == "claude" { // Claude to a separate Claude account: keep the Claude flags
				launchArgs = append(append([]string{}, switchArgs...), chat.Args...)
			}
		} else {
			mode, ok := ui.PickAgentChat(acc, from)
			if !ok {
				return
			}
			chat = ChatChoice{Mode: mode}
		}
	}
}
