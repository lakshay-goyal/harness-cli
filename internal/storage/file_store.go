// Package storage reads and writes files for the repositories.
//
// FileStore is one interface with two versions (the Strategy pattern):
//   - LocalFileStore  — real files on disk, used by the CLI
//   - MemoryFileStore — a map in memory, used by tests
//
// Repositories only ever see the FileStore interface, so tests can swap
// the real disk for memory without changing any other code.
package storage

import "harness_cli/internal/types"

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
