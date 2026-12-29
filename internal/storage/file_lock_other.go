//go:build !unix

package storage

import "os"

// lockFile does nothing here: only unix systems have this lock.
func lockFile(*os.File) error { return nil }

// tryLockFile does nothing here, for the same reason.
func tryLockFile(*os.File) error { return nil }

// unlockFile does nothing here, for the same reason.
func unlockFile(*os.File) error { return nil }
