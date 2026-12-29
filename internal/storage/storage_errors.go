package storage

import (
	"errors"
	"time"
)

// LockWaitLimit is how long WithLock waits for another process. Forge holds the lock only for moments, so a longer wait
// means that the other process was stopped.
const LockWaitLimit = 10 * time.Second

// ErrNotDirectory is returned when ListFiles is given the path of a file instead of a folder.
var ErrNotDirectory = errors.New("storage: path is a file, not a folder")

// ErrLockTimeout is returned by WithLock when another process held the lock for all of LockWaitLimit.
var ErrLockTimeout = errors.New("storage: another process holds the lock")

// ErrLockHeld is returned by TryLockFile when someone else holds the lock now.
var ErrLockHeld = errors.New("storage: someone else holds the lock now")

// ErrIsDirectory is returned when DeleteFile is given the path of a folder instead of a file.
var ErrIsDirectory = errors.New("storage: path is a folder, not a file")

// TemporaryFileSuffix ends the name of the file LocalFileStore.WriteFile writes before renaming it.
// ListFiles skips names with this suffix, so a file left behind by a crash is never listed.
const TemporaryFileSuffix = ".tmp"

// ErrSecretWritesNotSupported is returned by the WriteSecretFile of a store that cannot set file modes.
var ErrSecretWritesNotSupported = errors.New("storage: this store cannot write owner-only files")

// ErrNotInsideStore is returned when DeleteFolder is given the root folder itself or a path that leaves it, also
// through a link.
var ErrNotInsideStore = errors.New("storage: path is not a folder inside the store")
