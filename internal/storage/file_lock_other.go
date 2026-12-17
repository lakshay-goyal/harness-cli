//go:build !unix

package storage

import "os"

// lockFile does nothing here: only unix systems have this lock.
func lockFile(*os.File) error { return nil }
