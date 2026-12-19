package build

import (
	"path"
	"path/filepath"
	"strings"

	"harness_cli/internal/types"
)

// prefixedFileStore keeps one export folder of a project store as its own root. Test generation and the L1 runner
// use it so tests, fixtures and the node working directory live under exports/<framework>, never project root.
type prefixedFileStore struct {
	inner  types.FileStore
	prefix string
}

// newPrefixedFileStore wraps inner under prefix. An empty or "." prefix returns inner unchanged.
func newPrefixedFileStore(inner types.FileStore, prefix string) types.FileStore {
	cleaned := strings.Trim(strings.TrimSpace(prefix), "/")
	if cleaned == "" || cleaned == "." {
		return inner
	}
	return &prefixedFileStore{inner: inner, prefix: cleaned}
}

// fullPath puts the folder prefix in front of one path relative to the export folder.
func (store *prefixedFileStore) fullPath(relativePath string) string {
	if relativePath == "" || relativePath == "." {
		return store.prefix
	}
	return path.Join(store.prefix, relativePath)
}

// ReadFile reads a file inside the export folder.
func (store *prefixedFileStore) ReadFile(relativePath string) ([]byte, error) {
	return store.inner.ReadFile(store.fullPath(relativePath))
}

// WriteFile writes a file inside the export folder.
func (store *prefixedFileStore) WriteFile(relativePath string, data []byte) error {
	return store.inner.WriteFile(store.fullPath(relativePath), data)
}

// FileExists reports whether a file inside the export folder exists.
func (store *prefixedFileStore) FileExists(relativePath string) (bool, error) {
	return store.inner.FileExists(store.fullPath(relativePath))
}

// AppendFile appends to a file inside the export folder.
func (store *prefixedFileStore) AppendFile(relativePath string, data []byte) error {
	return store.inner.AppendFile(store.fullPath(relativePath), data)
}

// DeleteFile removes a file inside the export folder.
func (store *prefixedFileStore) DeleteFile(relativePath string) error {
	return store.inner.DeleteFile(store.fullPath(relativePath))
}

// ListFiles lists the files directly inside a folder of the export, relative to the export folder.
func (store *prefixedFileStore) ListFiles(relativeDirectory string) ([]string, error) {
	listed, err := store.inner.ListFiles(store.fullPath(relativeDirectory))
	if err != nil {
		return listed, err
	}
	stripped := []string{}
	prefix := store.prefix + "/"
	for _, filePath := range listed {
		stripped = append(stripped, strings.TrimPrefix(filePath, prefix))
	}
	return stripped, nil
}

// RootDirectory is the folder the L1 runner starts node in.
func (store *prefixedFileStore) RootDirectory() string {
	return filepath.Join(store.inner.RootDirectory(), filepath.FromSlash(store.prefix))
}
