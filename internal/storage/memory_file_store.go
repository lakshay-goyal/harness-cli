package storage

import (
	"io/fs"
	"sync"
)

// MemoryFileStore keeps files in a map. It is meant for tests: fast,
// isolated and nothing to clean up.
type MemoryFileStore struct {
	mutex sync.Mutex
	files map[string][]byte
}

// NewMemoryFileStore creates an empty in-memory FileStore.
func NewMemoryFileStore() *MemoryFileStore {
	return &MemoryFileStore{files: map[string][]byte{}}
}

// RootDirectory returns a fake folder name so error messages still read well.
func (store *MemoryFileStore) RootDirectory() string {
	return "memory://"
}

// ReadFile returns a copy of the saved data, or fs.ErrNotExist.
func (store *MemoryFileStore) ReadFile(relativePath string) ([]byte, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	data, found := store.files[relativePath]
	if !found {
		return nil, fs.ErrNotExist
	}
	return append([]byte(nil), data...), nil
}

// WriteFile saves a copy of the data.
func (store *MemoryFileStore) WriteFile(relativePath string, data []byte) error {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	store.files[relativePath] = append([]byte(nil), data...)
	return nil
}

// FileExists reports whether a file was saved under that path.
func (store *MemoryFileStore) FileExists(relativePath string) (bool, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()

	_, found := store.files[relativePath]
	return found, nil
}
