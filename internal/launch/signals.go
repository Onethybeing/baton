package launch

import (
	"os"
	"os/exec"
	"os/signal"
)

// RunForeground runs cmd while baton catches (and drops) Ctrl+C: the tool in front gets it (it shares
// the console / process group) and baton survives to offer "pass the baton". Catching, not ignoring:
// an ignored SIGINT would be inherited by the tool on Unix, which then couldn't handle Ctrl+C.
func RunForeground(cmd *exec.Cmd) error {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	defer signal.Stop(ch)
	return cmd.Run()
}
