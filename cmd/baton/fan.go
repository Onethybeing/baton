package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"time"

	"github.com/Onethybeing/baton/internal/fanout"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/spin"
)

const fanUsage = `usage: baton fan [watch] [run]          live dashboard of the newest (or given) run
       baton fan new <goal> | accounts | plan [run] | start [run] [bg|tabs] | status [run] | wait [run] [minutes]
       baton fan open <run> <id> | stop <run> <id> | collect [run] | cleanup [run] | list`

var reNumber = regexp.MustCompile(`^\d+$`)

// baton fan ...: fan-out (see internal/fanout and commands/fanout.md).
func cmdFan(args []string, out, errOut io.Writer) int {
	p := paths.FromEnv()
	sub, rest := "watch", args
	if len(args) > 0 {
		sub, rest = args[0], args[1:]
	}
	arg := func(i int) string {
		if i < len(rest) {
			return rest[i]
		}
		return ""
	}
	load := func(id string) *fanout.Run {
		dir, err := fanout.FindRun(p, id)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return nil
		}
		r, err := fanout.LoadRun(dir)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return nil
		}
		return r
	}
	fail := func(err error) int {
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		return 0
	}
	switch sub {
	case "new":
		cwd, _ := os.Getwd()
		goal := ""
		for i, a := range rest {
			if i > 0 {
				goal += " "
			}
			goal += a
		}
		r, notes, err := fanout.New(p, goal, cwd)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "run %s\nfolder %s\nWrite there: plan.json, brief.md, card-<id>.md (see /fanout).\n", r.ID, r.Dir)
		for _, n := range notes {
			fmt.Fprintln(out, n)
		}
		return 0
	case "accounts":
		fanout.AccountsTable(p, out)
		return 0
	case "plan":
		if r := load(arg(0)); r != nil && fanout.PrintPlan(p, r, out) {
			return 0
		}
		return 1
	case "start":
		id, mode, force := "", "bg", false
		for _, a := range rest {
			switch a {
			case "bg", "tabs":
				mode = a
			case "--force":
				force = true
			default:
				id = a
			}
		}
		if r := load(id); r != nil {
			return fail(fanout.Start(p, r, mode, force, out))
		}
		return 1
	case "status":
		if r := load(arg(0)); r != nil {
			fanout.Status(p, r, out)
			return 0
		}
		return 1
	case "watch":
		if r := load(arg(0)); r != nil {
			return fail(fanout.Watch(p, r, out))
		}
		return 1
	case "wait":
		id, mins := "", 60
		for _, a := range rest {
			if reNumber.MatchString(a) {
				mins, _ = strconv.Atoi(a)
			} else {
				id = a
			}
		}
		if r := load(id); r != nil {
			fanout.Wait(p, r, time.Duration(mins)*time.Minute, out)
			return 0
		}
		return 1
	case "open", "stop":
		if arg(1) == "" {
			fmt.Fprintf(errOut, "usage: baton fan %s <run> <id>\n", sub)
			return 2
		}
		r := load(arg(0))
		if r == nil {
			return 1
		}
		if sub == "open" {
			fmt.Fprintln(out, fanout.MoveToTerminal(r, fanout.ID(arg(1))))
		} else {
			fanout.Stop(r, fanout.ID(arg(1)))
			fmt.Fprintln(out, "Stopped.")
		}
		return 0
	case "collect":
		if r := load(arg(0)); r != nil {
			var buf bytes.Buffer
			stop := spin.Start("Merging finished workers")
			err := fanout.Collect(p, r, &buf)
			stop()
			out.Write(buf.Bytes())
			return fail(err)
		}
		return 1
	case "cleanup":
		if r := load(arg(0)); r != nil {
			fanout.Cleanup(p, r, out)
			return 0
		}
		return 1
	case "list":
		if arg(0) == "--json" {
			return printJSON(out, fanout.Runs(p))
		}
		fanout.List(p, out)
		return 0
	case "run": // internal: the worker wrapper
		interactive, resume := false, false
		for _, a := range rest[min(2, len(rest)):] {
			interactive = interactive || a == "-i"
			resume = resume || a == "--resume"
		}
		return fail(fanout.RunWorker(p, arg(0), arg(1), interactive, resume, out))
	case "help", "-h", "--help":
		fmt.Fprintln(out, fanUsage)
		return 0
	default: // baton fan <run id>: that run's dashboard (as the old launchers did)
		if _, err := fanout.FindRun(p, sub); err == nil {
			return cmdFan(append([]string{"watch"}, args...), out, errOut)
		}
		fmt.Fprintln(errOut, fanUsage)
		return 2
	}
}
