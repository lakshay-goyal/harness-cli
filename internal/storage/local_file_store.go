package storage

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// File and folder permissions for everything Forge writes.
const (
	folderPermission       = 0o755
	FilePermission         = 0o644
	secretFilePermission   = 0o600
	secretTemporaryPattern = ".secret-*" + TemporaryFileSuffix
	// TemporaryFilePrefix starts the name of WriteFile's temporary file.
	TemporaryFilePrefix = ".write-"
)

// lastLineBlockSize is how many bytes ReadLastLine reads at once. Most lines of the event log fit in one block.
const lastLineBlockSize = int64(16 * 1024)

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

// WriteFile saves data safely: it writes a new temporary file first and then renames it, so a crash never leaves a
// half-written file behind. The temporary file is created new (O_EXCL) under a random name, so an existing file or
// link is never opened or followed.
func (store *LocalFileStore) WriteFile(relativePath string, data []byte) error {
	fullPath := store.fullPath(relativePath)

	if err := os.MkdirAll(filepath.Dir(fullPath), folderPermission); err != nil {
		return err
	}

	// O_EXCL fails on any entry already at the path, a link included, so nothing a repo shipped is ever opened.
	temporaryPath := TemporaryFilePath(fullPath)
	temporaryFile, err := os.OpenFile(temporaryPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, FilePermission)
	if err != nil {
		return err
	}

	if err := WriteAndCloseFile(temporaryFile, data); err != nil {
		return errors.Join(err, os.Remove(temporaryPath))
	}
	if err := os.Rename(temporaryPath, fullPath); err != nil {
		return errors.Join(err, os.Remove(temporaryPath))
	}
	return nil
}

// TemporaryFilePath returns a new temporary path in fullPath's folder, for example
// ".write-7GQ2M4K3XW5ZB6YH2C4DNLJ3RA.tmp". The random part cannot be guessed, so no stale file or planted link sits
// at it, and the name leaves out the target's name, so its length never depends on it.
func TemporaryFilePath(fullPath string) string {
	return filepath.Join(filepath.Dir(fullPath), TemporaryFilePrefix+rand.Text()+TemporaryFileSuffix)
}

// WriteAndCloseFile writes data and closes the file, returning the write error joined with any close error,
// or the close error.
func WriteAndCloseFile(file *os.File, data []byte) error {
	if _, err := file.Write(data); err != nil {
		return errors.Join(err, file.Close())
	}
	return file.Close()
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

// IsSymbolicLink reports whether the path itself is a symbolic link. Lstat, not Stat: Stat would follow the link.
// A missing path is not a link. Only the last path element is checked, so a root reached through a link is fine.
func (store *LocalFileStore) IsSymbolicLink(relativePath string) (bool, error) {
	fileInfo, err := os.Lstat(store.fullPath(relativePath))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return fileInfo.Mode()&fs.ModeSymlink != 0, nil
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

	file, err := os.OpenFile(fullPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, FilePermission)
	if err != nil {
		return err
	}

	fileInfo, err := file.Stat()
	if err != nil {
		return errors.Join(err, file.Close())
	}

	if err := AppendWithoutPartialWrite(file, data, fileInfo.Size()); err != nil {
		return errors.Join(err, file.Close())
	}

	return file.Close()
}

// ReadLastLine reads the file backwards, one block at a time, until it has the whole last line. So the log of a long
// project costs no more than the log of a short one.
func (store *LocalFileStore) ReadLastLine(relativePath string) ([]byte, error) {
	file, err := os.Open(store.fullPath(relativePath))
	if err != nil {
		return nil, err
	}
	lastLine, readError := readLastLineOf(file)
	return lastLine, errors.Join(readError, file.Close())
}

// readLastLineOf returns the last line of an open file.
func readLastLineOf(file *os.File) ([]byte, error) {
	fileInfo, err := file.Stat()
	if err != nil {
		return nil, err
	}
	endOfFile := []byte{} // what was read so far: the end of the file
	blockStart := fileInfo.Size()
	for blockStart > 0 {
		blockSize := min(lastLineBlockSize, blockStart)
		blockStart -= blockSize
		block := make([]byte, blockSize)
		if _, err := file.ReadAt(block, blockStart); err != nil {
			return nil, err
		}
		endOfFile = slices.Concat(block, endOfFile)
		// The line is complete once the line break in front of it was read too.
		if bytes.ContainsRune(bytes.TrimSuffix(endOfFile, []byte{lineBreak}), lineBreak) {
			break
		}
	}
	return lastLineOf(endOfFile), nil
}

// FileSize returns the size in bytes of a file, or fs.ErrNotExist when it is missing.
func (store *LocalFileStore) FileSize(relativePath string) (int64, error) {
	fileInfo, err := os.Stat(store.fullPath(relativePath))
	if err != nil {
		return 0, err
	}
	return fileInfo.Size(), nil
}

// EndsWithLineBreak reads only the last byte of the file. A missing or empty file is true.
func (store *LocalFileStore) EndsWithLineBreak(relativePath string) (bool, error) {
	file, err := os.Open(store.fullPath(relativePath))
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	canStart, readError := endsWithLineBreak(file)
	return canStart, errors.Join(readError, file.Close())
}

// endsWithLineBreak reports whether the next line can start at the end of an open file.
func endsWithLineBreak(file *os.File) (bool, error) {
	fileInfo, err := file.Stat()
	if err != nil || fileInfo.Size() == 0 {
		return true, err
	}
	lastByte := make([]byte, 1)
	if _, err := file.ReadAt(lastByte, fileInfo.Size()-1); err != nil {
		return false, err
	}
	return nextLineCanStart(lastByte), nil
}

// WithLock holds a lock of the operating system on the root folder while the action runs. The lock needs no file of its
// own, and it is gone when the process ends, also when it is killed. A root folder that does not exist yet has nothing
// to protect.
func (store *LocalFileStore) WithLock(action func() error) error {
	rootFolder, err := os.Open(store.rootDirectory)
	if errors.Is(err, fs.ErrNotExist) {
		return action()
	}
	if err != nil {
		return err
	}
	if err := lockFile(rootFolder); err != nil {
		return errors.Join(err, rootFolder.Close())
	}
	actionError := action()
	// Closing the folder also gives the lock back.
	if closeError := rootFolder.Close(); closeError != nil {
		return errors.Join(actionError, closeError)
	}
	return actionError
}

// TryLockFile takes a lock of the operating system on the file and creates the file when it is missing. The file stays
// after the release: deleting it could give two processes a lock each.
// The caller must keep the release function: when nothing refers to it any more, Go closes the file and the lock is free.
func (store *LocalFileStore) TryLockFile(relativePath string) (func() error, error) {
	lockedFile, err := os.OpenFile(store.fullPath(relativePath), os.O_CREATE|os.O_RDWR, FilePermission)
	if errors.Is(err, fs.ErrNotExist) {
		return func() error { return nil }, nil
	}
	if err != nil {
		return nil, err
	}
	if err := tryLockFile(lockedFile); err != nil {
		return nil, errors.Join(err, lockedFile.Close())
	}
	release := func() error { return errors.Join(unlockFile(lockedFile), lockedFile.Close()) }
	return release, nil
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
		if entry.IsDir() || IsTemporaryFileName(entry.Name()) {
			continue
		}
		files = append(files, path.Join(cleanDirectory, entry.Name()))
	}
	sort.Strings(files)
	return files, nil
}

// ListDirectories returns the folders directly inside a folder as root-relative paths, sorted.
// Files and temporary files are skipped. A missing folder gives an empty list.
func (store *LocalFileStore) ListDirectories(relativeDirectory string) ([]string, error) {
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

	directories := []string{}
	for _, entry := range entries {
		if !entry.IsDir() || IsTemporaryFileName(entry.Name()) {
			continue
		}
		directories = append(directories, path.Join(cleanDirectory, entry.Name()))
	}
	sort.Strings(directories)
	return directories, nil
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

// AppendWithoutPartialWrite writes data to the end of target. When the write fails it
// cuts target back to originalSize and returns the write error (joined with any
// truncate error, so neither is lost).
func AppendWithoutPartialWrite(target appendTarget, data []byte, originalSize int64) error {
	_, writeError := target.Write(data)
	if writeError == nil {
		return nil
	}

	truncateError := target.Truncate(originalSize)
	return errors.Join(writeError, truncateError)
}

// IsTemporaryFileName reports whether a name is one WriteFile uses for its temporary file.
func IsTemporaryFileName(fileName string) bool {
	return strings.HasSuffix(fileName, TemporaryFileSuffix)
}

// fullPath joins the root folder and the relative path.
func (store *LocalFileStore) fullPath(relativePath string) string {
	return filepath.Join(store.rootDirectory, relativePath)
}

// DeleteFolder removes a folder with everything in it. os.RemoveAll removes a link and never follows it. A folder that
// lies outside the store because one above it is a link is never touched.
func (store *LocalFileStore) DeleteFolder(relativeDirectory string) error {
	if !isFolderBelowRoot(relativeDirectory) {
		return ErrNotInsideStore
	}
	folderPath := store.fullPath(relativeDirectory)
	isInside, err := store.isReallyInside(filepath.Dir(folderPath))
	if errors.Is(err, fs.ErrNotExist) {
		return nil // nothing to delete
	}
	if err != nil {
		return err
	}
	if !isInside {
		return ErrNotInsideStore
	}
	return os.RemoveAll(folderPath)
}

// isReallyInside reports whether a folder is still the root folder or below it when every link is followed.
func (store *LocalFileStore) isReallyInside(directory string) (bool, error) {
	realRoot, err := filepath.EvalSymlinks(store.rootDirectory)
	if err != nil {
		return false, err
	}
	realDirectory, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return false, err
	}
	pathFromRoot, err := filepath.Rel(realRoot, realDirectory)
	if err != nil {
		return false, err
	}
	return filepath.IsLocal(pathFromRoot), nil
}

// isFolderBelowRoot is false for the root folder itself and for a path that leaves it.
func isFolderBelowRoot(relativeDirectory string) bool {
	cleanDirectory := path.Clean(relativeDirectory)
	return cleanDirectory != "." && filepath.IsLocal(filepath.FromSlash(cleanDirectory))
}

// ListAllFiles returns every file below relativeDirectory, recursively, as root-relative paths in byte order.
// Temporary files are skipped and missing folders give an empty list.
func (store *LocalFileStore) ListAllFiles(relativeDirectory string) ([]string, error) {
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
	files := []string{}
	walkError := filepath.WalkDir(fullDirectory, func(filePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || IsTemporaryFileName(entry.Name()) {
			return nil
		}
		relativePath, relativeError := filepath.Rel(fullDirectory, filePath)
		if relativeError != nil {
			return relativeError
		}
		joined := path.Join(cleanDirectory, filepath.ToSlash(relativePath))
		files = append(files, joined)
		return nil
	})
	if walkError != nil {
		return nil, walkError
	}
	sort.Strings(files)
	return files, nil
}
