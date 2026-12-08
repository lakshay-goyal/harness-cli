//go:build !unix

package sidecar

import (
	"errors"
	"os"
	"os/exec"
)

// prepareProcessGroup does nothing outside Unix: there is no process group to create (spec §9 Q06).
// When the Start context ends, os/exec calls Cancel, which kills the process.
func prepareProcessGroup(command *exec.Cmd) {
	command.Cancel = func() error {
		return killProcessGroup(command.Process)
	}
}

// killProcessGroup kills the sidecar process itself. A process that is already gone is not an error.
func killProcessGroup(process *os.Process) error {
	err := process.Kill()
	if err == nil || errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}
