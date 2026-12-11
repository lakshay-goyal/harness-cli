package storage

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// File and folder permissions for everything Forge writes.
const (
	folderPermission       = 0o755
	filePermission         = 0o644
	secretFilePermission   = 0o600
	secretTemporaryPattern = ".secret-*" + temporaryFileSuffix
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

	temporaryPath := fullPath + temporaryFileSuffix
	if err := os.WriteFile(temporaryPath, data, filePermission); err != nil {
		return err
	}

	return os.Rename(temporaryPath, fullPath)
}

// WriteSecretFile saves data so only the owner can read it. The temporary file is created with mode 0600 by
// os.CreateTemp before any byte is written, so the secret is never readable by others, not even for a moment.
func (store *LocalFileStore) WriteSecretFile(relativePath string, data []byte) error {
	fullPath := store.fullPath(relativePath)

	if err := os.MkdirAll(filepath.Dir(fullPath), folderPermission); err != nil {
		return err
	}

	temporaryFile, err := os.CreateTemp(filepath.Dir(fullPath), secretTemporaryPattern)
	if err != nil {
		return err
	}
	temporaryPath := temporaryFile.Name()

	if err := writeAndCloseSecretFile(temporaryFile, data); err != nil {
		return errors.Join(err, os.Remove(temporaryPath))
	}
	if err := os.Rename(temporaryPath, fullPath); err != nil {
		return errors.Join(err, os.Remove(temporaryPath))
	}
	return nil
}

// writeAndCloseSecretFile writes data, makes sure the mode is 0600 and closes the file.
func writeAndCloseSecretFile(file *os.File, data []byte) error {
	if _, err := file.Write(data); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Chmod(secretFilePermission); err != nil {
		return errors.Join(err, file.Close())
	}
	return file.Close()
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

// AppendFile adds data to the end of the file. Missing folders and the file are created.
// If the write fails, the file is cut back to its old size, so no partial line is left.
func (store *LocalFileStore) AppendFile(relativePath string, data []byte) error {
	fullPath := store.fullPath(relativePath)

	if err := os.MkdirAll(filepath.Dir(fullPath), folderPermission); err != nil {
		return err
	}

	file, err := os.OpenFile(fullPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, filePermission)
	if err != nil {
		return err
	}

	fileInfo, err := file.Stat()
	if err != nil {
		return errors.Join(err, file.Close())
	}

	if err := appendWithoutPartialWrite(file, data, fileInfo.Size()); err != nil {
		return errors.Join(err, file.Close())
	}

	return file.Close()
}

// ListFiles returns the files directly inside a folder as root-relative paths, sorted.
// Sub-folders and temporary files are skipped. A missing folder gives an empty list.
func (store *LocalFileStore) ListFiles(relativeDirectory string) ([]string, error) {
	cleanDirectory := path.Clean(relativeDirectory)
	fullDirectory := store.fullPath(cleanDirectory)

	folderInfo, err := os.Stat(fullDirectory)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !folderInfo.IsDir() {
		return nil, ErrNotDirectory
	}

	entries, err := os.ReadDir(fullDirectory)
	if err != nil {
		return nil, err
	}

	files := []string{}
	for _, entry := range entries {
		if entry.IsDir() || isTemporaryFileName(entry.Name()) {
			continue
		}
		files = append(files, path.Join(cleanDirectory, entry.Name()))
	}
	sort.Strings(files)
	return files, nil
}

// DeleteFile removes one file. A missing file is not an error; a folder is refused.
// A symlink is removed itself, never its target, so it counts as a file here just as in ListFiles.
func (store *LocalFileStore) DeleteFile(relativePath string) error {
	fullPath := store.fullPath(relativePath)

	// Lstat, not Stat: Stat would follow a link to a folder and refuse the link.
	fileInfo, err := os.Lstat(fullPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fileInfo.IsDir() {
		return ErrIsDirectory
	}

	err = os.Remove(fullPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// appendTarget is the part of *os.File that appendWithoutPartialWrite needs.
// Tests pass a fake that fails part-way through a write.
type appendTarget interface {
	Write(data []byte) (int, error)
	Truncate(size int64) error
}

// appendWithoutPartialWrite writes data to the end of target. When the write fails it
// cuts target back to originalSize and returns the write error (joined with any
// truncate error, so neither is lost).
func appendWithoutPartialWrite(target appendTarget, data []byte, originalSize int64) error {
	_, writeError := target.Write(data)
	if writeError == nil {
		return nil
	}

	truncateError := target.Truncate(originalSize)
	return errors.Join(writeError, truncateError)
}

// isTemporaryFileName reports whether a name is one WriteFile uses for its temporary file.
func isTemporaryFileName(fileName string) bool {
	return strings.HasSuffix(fileName, temporaryFileSuffix)
}

// fullPath joins the root folder and the relative path.
func (store *LocalFileStore) fullPath(relativePath string) string {
	return filepath.Join(store.rootDirectory, relativePath)
}
