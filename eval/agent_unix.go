//go:build !windows

package eval

import "os/exec"

func agentShellCommand(cmdline string) *exec.Cmd {
	return exec.Command("sh", "-c", cmdline)
}
