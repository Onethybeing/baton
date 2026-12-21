//go:build !windows

package agents

import "os/exec"

func hide(*exec.Cmd) {}
