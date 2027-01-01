package main

import (
	"fmt"
	"io"

	"github.com/Onethybeing/baton/internal/notify"
	"github.com/Onethybeing/baton/internal/paths"
)

// notifyUsage is the usage line `baton notify --help` prints.
const notifyUsage = "usage: baton notify [on|off|test]"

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
		fmt.Fprintln(errOut, notifyUsage)
		return 2
	}
	return 0
}
