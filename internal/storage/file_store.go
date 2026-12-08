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
// fs.ErrNotExist (check it with errors.Is). Both versions clean every path
// first, so "a/./b", "a//b" and "a/x/../b" all name the file "a/b".
type FileStore interface {
	ReadFile(relativePath string) ([]byte, error)
	WriteFile(relativePath string, data []byte) error
	FileExists(relativePath string) (bool, error)
	// AppendFile adds data to the end of the file, creating folders and the file when missing.
	// On a failed write no part of data stays in the file.
	AppendFile(relativePath string, data []byte) error
	// ListFiles returns the files directly inside relativeDirectory as root-relative paths,
	// sorted, without sub-folders and without *.tmp names. A missing folder gives an empty list.
	// "" and "." mean the root folder. A path that names a file returns ErrNotDirectory.
	ListFiles(relativeDirectory string) ([]string, error)
	// DeleteFile removes one file. A missing file is not an error.
	// A path that names a folder returns ErrIsDirectory and removes nothing.
	DeleteFile(relativePath string) error
	// RootDirectory is the folder all paths are relative to (used in messages).
	RootDirectory() string
}
