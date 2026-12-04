package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/term"

	"github.com/Onethybeing/baton/internal/accounts"
	"github.com/Onethybeing/baton/internal/agents"
	"github.com/Onethybeing/baton/internal/launch"
	"github.com/Onethybeing/baton/internal/mascot"
	"github.com/Onethybeing/baton/internal/paths"
	"github.com/Onethybeing/baton/internal/tui"
)

// baton [claude flags]: pick an account and a chat, start it, and pass the baton on [S].
func cmdLaunch(args []string, out, errOut io.Writer) int {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	enableVT()
	mascot.Splash(version)
	p := paths.FromEnv()
	os.MkdirAll(p.BatonHome, 0o755)
	cwd, _ := os.Getwd()
	app := &tui.App{T: tui.NewTeaTerm(), P: p, Cwd: cwd, Now: time.Now,
		Installed: func() []string { return agents.Installed(p, true) }} // fresh: a tool may have just been installed
	launch.Loop(app, launch.Real{P: p, Out: out, Cwd: cwd}, args, accounts.ReadLast(p))
	return 0
}
