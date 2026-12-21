//go:build !linux && !android && !ios

package qishui

import "os/exec"

func configureChromiumCmd(cmd *exec.Cmd) {
	_ = cmd
}
