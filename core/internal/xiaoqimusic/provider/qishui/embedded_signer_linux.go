//go:build linux && !android

package qishui

import (
	"os/exec"
	"syscall"
)

func configureChromiumCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Pdeathsig: syscall.SIGTERM,
	}
}
