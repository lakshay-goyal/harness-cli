// Package storage reads and writes files for the repositories.
//
// FileStore is one interface with two versions (the Strategy pattern):
//   - LocalFileStore  — real files on disk, used by the CLI
//   - MemoryFileStore — a map in memory, used by tests
//
// Repositories only ever see the FileStore interface, so tests can swap
// the real disk for memory without changing any other code.
package storage

// FileStore saves and loads files by a path relative to its root folder.
//
// When a file does not exist, ReadFile returns an error that matches
// fs.ErrNotExist (check it with errors.Is).
type FileStore interface {
	ReadFile(relativePath string) ([]byte, error)
	WriteFile(relativePath string, data []byte) error
	FileExists(relativePath string) (bool, error)
	// RootDirectory is the folder all paths are relative to (used in messages).
	RootDirectory() string
}
