package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

	"github.com/Onethybeing/baton/internal/notify"
	"github.com/Onethybeing/baton/internal/paths"
)

// baton notify [on|off|test]: desktop notifications when fan-out workers finish (off by default).
func cmdNotify(args []string, out, errOut io.Writer) int {
	p := paths.FromEnv()
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "":
		state := "off"
		if notify.Enabled(p) {
			state = "on"
		}
		fmt.Fprintf(out, "Notifications are %s (baton notify on|off|test).\n", state)
	case "on", "off":
		if err := notify.SetEnabled(p, sub == "on"); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintf(out, "Notifications %s.\n", sub)
	case "test":
		if !notify.Enabled(p) {
			fmt.Fprintln(out, "Notifications are off; turn them on with: baton notify on")
			return 0
		}
		notify.Send(p, "baton", "notifications work")
		fmt.Fprintln(out, "Sent a test notification.")
	default:
		fmt.Fprintln(errOut, "usage: baton notify [on|off|test]")
		return 2
	}
	return 0
}

// notifyHook is Claude Code's Notification hook: Claude waits for a permission or an answer.
// With notifications on (baton notify on) it shows a desktop alert; otherwise it does nothing.
func notifyHook(in io.Reader) {
	p := paths.FromEnv()
	if !notify.Enabled(p) {
		return
	}
	var e struct {
		Message string `json:"message"`
		Cwd     string `json:"cwd"`
	}
	b, _ := io.ReadAll(io.LimitReader(in, 64<<10))
	if json.Unmarshal(b, &e) != nil || e.Message == "" {
		return
	}
	body := e.Message
	if e.Cwd != "" {
		body += " (" + filepath.Base(e.Cwd) + ")"
	}
	notify.Send(p, "Claude needs you", body)
}
