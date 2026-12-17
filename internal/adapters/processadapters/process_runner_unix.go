//go:build unix

package processadapters

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// IsProcessRunning reports whether a process with this id exists, also one of another user. Signal 0 sends nothing.
func IsProcessRunning(processID int) bool {
	if processID <= 0 {
		return false // 0 and negative numbers name process groups
	}
	err := syscall.Kill(processID, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// configureProcessGroup starts the program in its own process group and, on cancel,
// kills the whole group so the program's children do not keep running.
func configureProcessGroup(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
