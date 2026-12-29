//go:build unix

package storage

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// lockTryPause is the pause between two tries to get a lock that another process holds.
const lockTryPause = 20 * time.Millisecond

// lockFile tries until this open file has the exclusive lock, and gives up with ErrLockTimeout after LockWaitLimit.
// A file system without locks gives none, and Forge works there as it did before.
func lockFile(file *os.File) error {
	lastTry := time.Now().Add(LockWaitLimit)
	for {
		err := tryLockFile(file)
		if !errors.Is(err, ErrLockHeld) {
			return err
		}
		if time.Now().After(lastTry) {
			return ErrLockTimeout
		}
		time.Sleep(lockTryPause)
	}
}

// tryLockFile tries once to get the exclusive lock, and returns ErrLockHeld when someone else has it.
func tryLockFile(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	for errors.Is(err, syscall.EINTR) { // a signal came in, so try again
		err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	}
	if err == nil || MeansNoLocksHere(err) {
		return nil
	}
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrLockHeld
	}
	return err
}

// unlockFile gives the lock back at once. Closing the file is not enough: a program that Forge starts at this moment
// shares the open file until it really runs.
func unlockFile(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	if err == nil || MeansNoLocksHere(err) {
		return nil
	}
	return err
}

// MeansNoLocksHere reports whether the error says that this file system has no locks. Go's ErrUnsupported covers
// ENOSYS, ENOTSUP and EOPNOTSUPP; a network disk without a lock server says ENOLCK.
func MeansNoLocksHere(err error) bool {
	return errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.ENOLCK)
}
