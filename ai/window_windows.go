package ai

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps the black window of a command away.
func hideWindow(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
