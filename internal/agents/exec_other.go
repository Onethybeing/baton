//go:build !windows

package agents

import "os/exec"

func resolve(path string, args []string) (*exec.Cmd, error) { return exec.Command(path, args...), nil }
