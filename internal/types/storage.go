package types

// LinkCheckingFileStore is a FileStore that can tell whether a path is a symbolic link.
// Only repositories that refuse to follow links need it, so the plain FileStore stays small.
type LinkCheckingFileStore interface {
	FileStore
	// IsSymbolicLink reports whether the path itself is a symbolic link, without following it.
	// A missing path is (false, nil).
	IsSymbolicLink(relativePath string) (bool, error)
}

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

// DirectoryListingFileStore is a FileStore that can list the folders directly inside a folder. Only the Python
// environment readiness check needs it, to read installed package metadata without starting Python.
type DirectoryListingFileStore interface {
	// ListDirectories returns the folders directly inside relativeDirectory as root-relative paths, sorted.
	// A missing folder gives an empty list. A path that names a file returns ErrNotDirectory.
	ListDirectories(relativeDirectory string) ([]string, error)
}

// FolderDeletingStore is a FileStore that can also remove a whole folder. Only a Python environment needs it: an
// install fills a folder with thousands of files that no list names.
type FolderDeletingStore interface {
	// DeleteFolder removes a folder with everything in it. A missing folder is not an error. A link is removed, never
	// followed. The root folder and a path outside it are refused with ErrNotInsideStore.
	DeleteFolder(relativeDirectory string) error
}

// SecretFileStore is a FileStore that can also write a file only its owner may read (mode 0600).
// Only files with private content need it (the credentials, .env and the saved chats), so the plain FileStore stays small.
type SecretFileStore interface {
	FileStore
	// WriteSecretFile saves data atomically, like WriteFile, but the file is readable and writable by its owner
	// only, also when it already existed with a wider mode.
	WriteSecretFile(relativePath string, data []byte) error
}

// LastLineFileStore is a FileStore that can read the last line of a file without reading the file completely.
// Only the event repository needs it, so the plain FileStore stays small.
type LastLineFileStore interface {
	FileStore
	// ReadLastLine returns the last line without its "\n". An empty file gives an empty line, and a missing file an
	// error that matches fs.ErrNotExist.
	ReadLastLine(relativePath string) ([]byte, error)
	// EndsWithLineBreak reports whether the next line can start at the end of the file. A missing or empty file is true.
	EndsWithLineBreak(relativePath string) (bool, error)
}

// LockingFileStore is a FileStore that lets one Forge process at a time change a file that it read before.
// Only the phase service needs it, so the plain FileStore stays small.
type LockingFileStore interface {
	FileStore
	// WithLock runs the action while no one else, in this or another process, runs one on the same root folder.
	// The action must not call WithLock again. When someone else holds the lock too long, the action does not run and the
	// error is storage.ErrLockTimeout.
	WithLock(action func() error) error
}

// FileLockingStore is a FileStore with locks that are held for long, each with its own file: the phase
// lock of a project and the lock of an open chat. The lock of LockingFileStore must stay free for short changes.
type FileLockingStore interface {
	// TryLockFile takes the lock of this file and returns the function that gives it back. It never waits: when someone
	// else, in this or another process, holds it, the error is storage.ErrLockHeld. When the root folder does not exist
	// yet, or the file system has no locks, there is no lock and no error. The system frees the lock of a process that
	// ends or is killed.
	TryLockFile(relativePath string) (release func() error, err error)
}
