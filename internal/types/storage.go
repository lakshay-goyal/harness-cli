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

// FolderDeletingStore is a FileStore that can also remove a whole folder. Only a Python environment needs it: an
// install fills a folder with thousands of files that no list names.
type FolderDeletingStore interface {
	// DeleteFolder removes a folder with everything in it. A missing folder is not an error. A link is removed, never
	// followed. The root folder and a path outside it are refused with ErrNotInsideStore.
	DeleteFolder(relativeDirectory string) error
}

// SecretFileStore is a FileStore that can also write a file only its owner may read (mode 0600).
// Only the credentials repository needs it, so the plain FileStore stays small.
type SecretFileStore interface {
	FileStore
	// WriteSecretFile saves data atomically, like WriteFile, but the file is readable and writable by its owner
	// only, also when it already existed with a wider mode.
	WriteSecretFile(relativePath string, data []byte) error
}
