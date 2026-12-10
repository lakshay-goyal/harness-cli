package deployadapters

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// runLockFilePermission is the mode of the run lock and takeover files.
const runLockFilePermission = 0o644

// runLockTakeoverSuffix names the second lock file that guards a stale-lock takeover (S51 D20).
const runLockTakeoverSuffix = ".takeover"

// RunLock is the one-live-run lock file. It holds no staleness rule: the service decides what is stale.
type RunLock interface {
	// TryAcquire creates the lock with content; false means it is already held.
	TryAcquire(content []byte) (bool, error)
	// ReadHolder returns the lock content; fs.ErrNotExist when the lock is free.
	ReadHolder() ([]byte, error)
	// Release removes the lock; a missing lock is not an error.
	Release() error
	// ReplaceStale takes <lockPath>.takeover (exclusive create; held → false), re-reads the lock, and only when it is
	// byte-equal to expectedHolder removes it and exclusive-creates it with content. The takeover file it made is
	// removed on every path.
	ReplaceStale(expectedHolder, content []byte) (bool, error)
}

// fileRunLock is a RunLock on an exclusive-create file.
type fileRunLock struct {
	lockPath string
}

// NewFileRunLock returns a RunLock on lockPath. The folder is created when the lock is first taken.
func NewFileRunLock(lockPath string) RunLock {
	return &fileRunLock{lockPath: lockPath}
}

// TryAcquire creates the lock file with content, failing (false) when it already exists.
func (runLock *fileRunLock) TryAcquire(content []byte) (bool, error) {
	return createFileExclusively(runLock.lockPath, content)
}

// ReadHolder returns what the lock file holds.
func (runLock *fileRunLock) ReadHolder() ([]byte, error) {
	return os.ReadFile(runLock.lockPath)
}

// Release removes the lock file.
func (runLock *fileRunLock) Release() error {
	return removeFileIfPresent(runLock.lockPath)
}

// ReplaceStale swaps the lock content only when it still equals expectedHolder, under the takeover file, so two
// processes that both found the same stale lock cannot both take it.
func (runLock *fileRunLock) ReplaceStale(expectedHolder, content []byte) (bool, error) {
	takeoverPath := runLock.lockPath + runLockTakeoverSuffix
	takeoverTaken, err := createFileExclusively(takeoverPath, nil)
	if err != nil || !takeoverTaken {
		return false, err
	}
	replaced, replaceError := runLock.replaceIfHolderIs(expectedHolder, content)
	removeError := removeFileIfPresent(takeoverPath)
	if replaceError != nil || removeError != nil {
		return false, errors.Join(replaceError, removeError)
	}
	return replaced, nil
}

// replaceIfHolderIs removes the lock and creates it with content, but only when it holds exactly expectedHolder.
func (runLock *fileRunLock) replaceIfHolderIs(expectedHolder, content []byte) (bool, error) {
	currentHolder, err := os.ReadFile(runLock.lockPath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !bytes.Equal(currentHolder, expectedHolder) {
		return false, nil
	}
	if err := removeFileIfPresent(runLock.lockPath); err != nil {
		return false, err
	}
	return createFileExclusively(runLock.lockPath, content)
}

// createFileExclusively creates path with content, creating its folder. False means it exists. The content is written
// to a temporary file first and then hard-linked to path (the link fails when path exists), so nobody can ever read
// the file while it is still empty.
func createFileExclusively(path string, content []byte) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), schedulerFolderPermission); err != nil {
		return false, err
	}
	temporaryPath, err := writeTemporaryLockFile(path, content)
	if err != nil {
		return false, err
	}
	linkError := os.Link(temporaryPath, path)
	removeError := os.Remove(temporaryPath)
	if errors.Is(linkError, fs.ErrExist) {
		return false, removeError
	}
	if linkError != nil {
		return false, errors.Join(linkError, removeError)
	}
	if removeError != nil {
		// The lock is ours but the temporary file stayed; give the lock back so it is not left held.
		return false, errors.Join(removeError, os.Remove(path))
	}
	return true, nil
}

// writeTemporaryLockFile writes content to a new temporary file next to path (mode 0644) and returns its path. A
// temporary file that cannot be written whole is removed.
func writeTemporaryLockFile(path string, content []byte) (string, error) {
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return "", err
	}
	_, writeError := file.Write(content)
	chmodError := file.Chmod(runLockFilePermission)
	closeError := file.Close()
	if writeError != nil || chmodError != nil || closeError != nil {
		removeError := os.Remove(file.Name())
		return "", errors.Join(writeError, chmodError, closeError, removeError)
	}
	return file.Name(), nil
}

// removeFileIfPresent removes path; a missing file is not an error.
func removeFileIfPresent(path string) error {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
