//go:build !unix

package processadapters

import (
	"os"
	"os/exec"
)

// IsProcessRunning reports whether a process with this id exists: on Windows it cannot be opened when it does not.
func IsProcessRunning(processID int) bool {
	process, err := os.FindProcess(processID)
	if err != nil {
		return false
	}
	return process.Release() == nil
}

// configureProcessGroup does nothing here: the default cancel kills the program itself.
func configureProcessGroup(command *exec.Cmd) {}
