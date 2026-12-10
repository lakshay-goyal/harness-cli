//go:build unix

package processadapters

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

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
