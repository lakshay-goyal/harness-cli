//go:build unix

package storage

import (
	"errors"
	"os"
	"syscall"
)

// lockFile waits until this open file has the exclusive lock. A file system without locks gives none, and Forge works
// there as it did before.
func lockFile(file *os.File) error {
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
		if errors.Is(err, syscall.EINTR) {
			continue // a signal came in while waiting
		}
		if errors.Is(err, syscall.ENOTSUP) {
			return nil
		}
		return err
	}
}
