// Package storage reads and writes files for the repositories.
//
// FileStore is one interface with two versions (the Strategy pattern):
//   - LocalFileStore  — real files on disk, used by the CLI
//   - MemoryFileStore — a map in memory, used by tests
//
// Repositories only ever see the FileStore interface, so tests can swap
// the real disk for memory without changing any other code.
package storage

import (
	"bytes"
	"errors"
	"io/fs"

	"harness_cli/internal/types"
)

// lineBreak ends a line of a text file.
const lineBreak = '\n'

// AsSecretFileStore returns the store itself when it can write secret files (LocalFileStore, MemoryFileStore).
// Any other FileStore is wrapped so that WriteSecretFile fails with ErrSecretWritesNotSupported: a secret is never
// written with a mode others can read.
func AsSecretFileStore(fileStore types.FileStore) types.SecretFileStore {
	secretFileStore, canWriteSecrets := fileStore.(types.SecretFileStore)
	if canWriteSecrets {
		return secretFileStore
	}
	return noSecretWritesFileStore{FileStore: fileStore}
}

// noSecretWritesFileStore is a FileStore whose secret writes always fail.
type noSecretWritesFileStore struct {
	types.FileStore
}

// WriteSecretFile refuses: the wrapped store cannot keep the file private.
func (noSecretWritesFileStore) WriteSecretFile(string, []byte) error {
	return ErrSecretWritesNotSupported
}

// AsLastLineFileStore returns the store itself when it can read a last line (LocalFileStore, MemoryFileStore).
// Any other FileStore is wrapped: it reads the whole file and keeps the last line.
func AsLastLineFileStore(fileStore types.FileStore) types.LastLineFileStore {
	lastLineFileStore, canReadLastLine := fileStore.(types.LastLineFileStore)
	if canReadLastLine {
		return lastLineFileStore
	}
	return wholeFileLastLineStore{FileStore: fileStore}
}

// wholeFileLastLineStore is a FileStore that reads the whole file to find its last line.
type wholeFileLastLineStore struct {
	types.FileStore
}

// ReadLastLine returns the last line of the file.
func (store wholeFileLastLineStore) ReadLastLine(relativePath string) ([]byte, error) {
	data, err := store.ReadFile(relativePath)
	if err != nil {
		return nil, err
	}
	return lastLineOf(data), nil
}

// EndsWithLineBreak reports whether the next line can start at the end of the file.
func (store wholeFileLastLineStore) EndsWithLineBreak(relativePath string) (bool, error) {
	data, err := store.ReadFile(relativePath)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return nextLineCanStart(data), nil
}

// nextLineCanStart reports whether the data is empty or ends with a line break.
func nextLineCanStart(data []byte) bool {
	return len(data) == 0 || data[len(data)-1] == lineBreak
}

// AsLockingFileStore returns the store itself when it has a lock (LocalFileStore, MemoryFileStore). Any other FileStore
// is wrapped and has no lock.
func AsLockingFileStore(fileStore types.FileStore) types.LockingFileStore {
	lockingFileStore, hasLock := fileStore.(types.LockingFileStore)
	if hasLock {
		return lockingFileStore
	}
	return unlockedFileStore{FileStore: fileStore}
}

// unlockedFileStore is a FileStore without a lock.
type unlockedFileStore struct {
	types.FileStore
}

// WithLock runs the action at once.
func (unlockedFileStore) WithLock(action func() error) error { return action() }

// lastLineOf returns the text after the last line break. A line break at the very end only ends the last line.
func lastLineOf(data []byte) []byte {
	withoutLineEnd := bytes.TrimSuffix(data, []byte{lineBreak})
	return withoutLineEnd[bytes.LastIndexByte(withoutLineEnd, lineBreak)+1:]
}
