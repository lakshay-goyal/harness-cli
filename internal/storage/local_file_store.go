package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// File and folder permissions for everything Forge writes.
const (
	folderPermission = 0o755
	filePermission   = 0o644
)

// LocalFileStore keeps files on the real disk inside rootDirectory.
type LocalFileStore struct {
	rootDirectory string
}

// NewLocalFileStore creates a FileStore rooted at the given folder.
// The folder is created on the first write, not here.
func NewLocalFileStore(rootDirectory string) *LocalFileStore {
	return &LocalFileStore{rootDirectory: rootDirectory}
}

// RootDirectory returns the folder all paths are relative to.
func (store *LocalFileStore) RootDirectory() string {
	return store.rootDirectory
}

// ReadFile returns the content of a file.
func (store *LocalFileStore) ReadFile(relativePath string) ([]byte, error) {
	return os.ReadFile(store.fullPath(relativePath))
}

// WriteFile saves data safely: it writes a temporary file first and then
// renames it, so a crash never leaves a half-written file behind.
func (store *LocalFileStore) WriteFile(relativePath string, data []byte) error {
	fullPath := store.fullPath(relativePath)

	if err := os.MkdirAll(filepath.Dir(fullPath), folderPermission); err != nil {
		return err
	}

	temporaryPath := fullPath + ".tmp"
	if err := os.WriteFile(temporaryPath, data, filePermission); err != nil {
		return err
	}

	return os.Rename(temporaryPath, fullPath)
}

// FileExists reports whether the file is there.
func (store *LocalFileStore) FileExists(relativePath string) (bool, error) {
	_, err := os.Stat(store.fullPath(relativePath))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// fullPath joins the root folder and the relative path.
func (store *LocalFileStore) fullPath(relativePath string) string {
	return filepath.Join(store.rootDirectory, relativePath)
}
