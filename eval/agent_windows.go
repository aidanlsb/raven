//go:build windows

package eval

import (
	"os/exec"
	"syscall"
)

func agentShellCommand(cmdline string) *exec.Cmd {
	// Set CmdLine directly. exec.Command would escape quotes as \", and
	// cmd.exe would pass those backslashes through to the agent.
	// /S strips the outer quotes and leaves cmdline unchanged.
	cmd := exec.Command("cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: `cmd /S /C "` + cmdline + `"`,
	}
	return cmd
}
