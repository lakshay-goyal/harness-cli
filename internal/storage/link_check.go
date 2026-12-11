package storage

import "errors"

// ErrSymbolicLink is returned for a file that is a symbolic link where the caller refuses to follow links.
var ErrSymbolicLink = errors.New("storage: the file is a symbolic link, and Forge does not read files through links")

// LinkCheckingFileStore is a FileStore that can tell whether a path is a symbolic link.
// Only repositories that refuse to follow links need it, so the plain FileStore stays small.
type LinkCheckingFileStore interface {
	FileStore
	// IsSymbolicLink reports whether the path itself is a symbolic link, without following it.
	// A missing path is (false, nil).
	IsSymbolicLink(relativePath string) (bool, error)
}

// AsLinkCheckingFileStore returns the store itself when it can check links (LocalFileStore). Any other store
// (MemoryFileStore, test fakes) is wrapped so IsSymbolicLink reports no link: such stores hold no links.
func AsLinkCheckingFileStore(fileStore FileStore) LinkCheckingFileStore {
	linkCheckingFileStore, canCheckLinks := fileStore.(LinkCheckingFileStore)
	if canCheckLinks {
		return linkCheckingFileStore
	}
	return noLinksFileStore{FileStore: fileStore}
}

// noLinksFileStore is a FileStore that holds no symbolic links.
type noLinksFileStore struct {
	FileStore
}

// IsSymbolicLink always reports no link.
func (noLinksFileStore) IsSymbolicLink(string) (bool, error) {
	return false, nil
}
