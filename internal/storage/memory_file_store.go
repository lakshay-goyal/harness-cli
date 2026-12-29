package storage

import (
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
)

// rootDirectoryPath is what path.Clean gives for "" and ".": the root folder.
const rootDirectoryPath = "."

// MemoryFileStore keeps files in a map. It is meant for tests: fast,
// isolated and nothing to clean up. Every key is a clean path (see cleanPath).
type MemoryFileStore struct {
	mutex sync.Mutex
	// changeMutex is the lock of WithLock. It is another one, because the action reads and writes files itself.
	changeMutex sync.Mutex
	files       map[string][]byte
	// heldLocks are the names that TryLockFile gave to someone who did not release them yet.
	heldLocks map[string]bool
}

// NewMemoryFileStore creates an empty in-memory FileStore.
func NewMemoryFileStore() *MemoryFileStore {
	return &MemoryFileStore{files: map[string][]byte{}, heldLocks: map[string]bool{}}
}

// RootDirectory returns a fake folder name so error messages still read well.
func (store *MemoryFileStore) RootDirectory() string {
	return "memory://"
}

// ReadFile returns a copy of the saved data, or fs.ErrNotExist.
func (store *MemoryFileStore) ReadFile(relativePath string) ([]byte, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	data, found := store.files[cleanPath(relativePath)]
	if !found {
		return nil, fs.ErrNotExist
	}
	return append([]byte(nil), data...), nil
}

// WriteFile saves a copy of the data.
func (store *MemoryFileStore) WriteFile(relativePath string, data []byte) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	store.files[cleanPath(relativePath)] = append([]byte(nil), data...)
	return nil
}

// WriteSecretFile saves a copy of the data. Memory has no file modes, so it is the same as WriteFile.
func (store *MemoryFileStore) WriteSecretFile(relativePath string, data []byte) error {
	return store.WriteFile(relativePath, data)
}

// FileExists reports whether a file was saved under that path.
func (store *MemoryFileStore) FileExists(relativePath string) (bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	_, found := store.files[cleanPath(relativePath)]
	return found, nil
}

// ReadLastLine returns a copy of the last line, or fs.ErrNotExist.
func (store *MemoryFileStore) ReadLastLine(relativePath string) ([]byte, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	data, found := store.files[cleanPath(relativePath)]
	if !found {
		return nil, fs.ErrNotExist
	}
	return append([]byte(nil), lastLineOf(data)...), nil
}

// EndsWithLineBreak reports whether the next line can start at the end of the file.
func (store *MemoryFileStore) EndsWithLineBreak(relativePath string) (bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return nextLineCanStart(store.files[cleanPath(relativePath)]), nil
}

// WithLock runs the action while no other one runs on this store.
func (store *MemoryFileStore) WithLock(action func() error) error {
	store.changeMutex.Lock()
	defer store.changeMutex.Unlock()
	return action()
}

// TryLockFile takes the lock with this name. Two services on one memory store are two processes for it. No file is
// created.
func (store *MemoryFileStore) TryLockFile(relativePath string) (func() error, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	key := cleanPath(relativePath)
	if store.heldLocks[key] {
		return nil, ErrLockHeld
	}
	store.heldLocks[key] = true
	release := func() error {
		store.mutex.Lock()
		defer store.mutex.Unlock()
		delete(store.heldLocks, key)
		return nil
	}
	return release, nil
}

// AppendFile adds a copy of data to the end of the file, creating the file when missing.
func (store *MemoryFileStore) AppendFile(relativePath string, data []byte) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	key := cleanPath(relativePath)
	oldData := store.files[key]

	newData := make([]byte, 0, len(oldData)+len(data))
	newData = append(newData, oldData...)
	newData = append(newData, data...)
	store.files[key] = newData
	return nil
}

// ListFiles returns the files directly inside a folder as root-relative paths, sorted.
// Files in sub-folders and temporary files are skipped. A missing folder gives an empty list.
func (store *MemoryFileStore) ListFiles(relativeDirectory string) ([]string, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	directory := cleanPath(relativeDirectory)
	if _, isFile := store.files[directory]; isFile {
		return nil, ErrNotDirectory
	}

	prefix := folderPrefix(directory)
	files := []string{}
	for key := range store.files {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		nameInsideFolder := strings.TrimPrefix(key, prefix)
		if strings.Contains(nameInsideFolder, "/") || IsTemporaryFileName(nameInsideFolder) {
			continue
		}
		files = append(files, key)
	}
	sort.Strings(files)
	return files, nil
}

// ListDirectories returns the folders implied by saved files directly inside a folder as root-relative paths, sorted.
// A missing folder gives an empty list.
func (store *MemoryFileStore) ListDirectories(relativeDirectory string) ([]string, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	directory := cleanPath(relativeDirectory)
	if _, isFile := store.files[directory]; isFile {
		return nil, ErrNotDirectory
	}

	prefix := folderPrefix(directory)
	directories := map[string]bool{}
	for key := range store.files {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		nameInsideFolder := strings.TrimPrefix(key, prefix)
		separator := strings.Index(nameInsideFolder, "/")
		if separator <= 0 {
			continue
		}
		directories[path.Join(directory, nameInsideFolder[:separator])] = true
	}
	paths := []string{}
	for directoryPath := range directories {
		paths = append(paths, directoryPath)
	}
	sort.Strings(paths)
	return paths, nil
}

// DeleteFile removes one file. A missing file is not an error; a folder is refused.
func (store *MemoryFileStore) DeleteFile(relativePath string) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	key := cleanPath(relativePath)
	if _, isFile := store.files[key]; isFile {
		delete(store.files, key)
		return nil
	}
	if store.isFolder(key) {
		return ErrIsDirectory
	}
	return nil
}

// isFolder reports whether some saved file lives inside the folder. The caller holds the mutex.
func (store *MemoryFileStore) isFolder(directory string) bool {
	prefix := folderPrefix(directory)
	for key := range store.files {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// cleanPath turns "a/./b", "a//b" and "a/x/../b" into "a/b", the way filepath.Join
// does for LocalFileStore, so both stores agree on which file a path names.
func cleanPath(relativePath string) string {
	return path.Clean(relativePath)
}

// folderPrefix is the start every key inside the folder has: "research/" for
// "research", and "" for the root folder.
func folderPrefix(directory string) string {
	if directory == rootDirectoryPath {
		return ""
	}
	return directory + "/"
}

// DeleteFolder removes every saved file below a folder.
func (store *MemoryFileStore) DeleteFolder(relativeDirectory string) error {
	if !isFolderBelowRoot(relativeDirectory) {
		return ErrNotInsideStore
	}
	store.mutex.Lock()
	defer store.mutex.Unlock()

	folderPrefix := path.Clean(relativeDirectory) + "/"
	for filePath := range store.files {
		if strings.HasPrefix(filePath, folderPrefix) {
			delete(store.files, filePath)
		}
	}
	return nil
}

// ListAllFiles returns every saved file below relativeDirectory, recursively, in byte order.
func (store *MemoryFileStore) ListAllFiles(relativeDirectory string) ([]string, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	directory := cleanPath(relativeDirectory)
	if _, isFile := store.files[directory]; isFile {
		return nil, ErrNotDirectory
	}
	prefix := folderPrefix(directory)
	files := []string{}
	for key := range store.files {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		if IsTemporaryFileName(path.Base(key)) {
			continue
		}
		files = append(files, key)
	}
	sort.Strings(files)
	return files, nil
}
