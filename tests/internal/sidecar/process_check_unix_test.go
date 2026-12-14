//go:build unix

package sidecar_test

import (
	"errors"
	"syscall"
)

// processIsRunning reports whether a process with this id still exists. A zombie (a child that
// exited but was never waited for) still exists, so this also catches a missing Wait.
func processIsRunning(pid int) bool {
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	return errors.Is(err, syscall.EPERM)
}
