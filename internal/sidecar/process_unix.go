//go:build unix

package sidecar

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// prepareProcessGroup makes the sidecar the leader of its own process group, so that killing the group also
// kills the child processes the SDK starts, which can hold the pipes open (spec D06). When the Start context
// ends, os/exec calls Cancel, which kills the whole group.
func prepareProcessGroup(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		return killProcessGroup(command.Process)
	}
}

// killProcessGroup kills every process in the sidecar's group. A group that is already gone is not an error.
func killProcessGroup(process *os.Process) error {
	err := syscall.Kill(-process.Pid, syscall.SIGKILL)
	if err == nil || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	// The group could not be signalled; kill at least the sidecar itself.
	err = process.Kill()
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}
