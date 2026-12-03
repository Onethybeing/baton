package launch

import (
	"os"
	"os/exec"
	"os/signal"
)

// runForeground runs cmd while baton ignores Ctrl+C: the tool in front gets it (it shares the
// console / process group), and baton survives to offer "pass the baton" afterwards.
func runForeground(cmd *exec.Cmd) error {
	signal.Ignore(os.Interrupt)
	defer signal.Reset(os.Interrupt)
	return cmd.Run()
}
