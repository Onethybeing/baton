package agents

import "os/exec"

// Command builds the command that starts tool `name` with args, passing every argument verbatim.
// On Windows, npm installs tools as .cmd shims; those are resolved to their real target (see
// exec_windows.go) so cmd.exe never re-parses the arguments.
func Command(name string, args []string) (*exec.Cmd, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, err
	}
	return resolve(path, args)
}
