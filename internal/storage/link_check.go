package storage

import (
	"errors"

	"harness_cli/internal/types"
)

// ErrSymbolicLink is returned for a file that is a symbolic link where the caller refuses to follow links.
var ErrSymbolicLink = errors.New("storage: the file is a symbolic link, and Forge does not read files through links")

// AsLinkCheckingFileStore returns the store itself when it can check links (LocalFileStore). Any other store
// (MemoryFileStore, test fakes) is wrapped so IsSymbolicLink reports no link: such stores hold no links.
func AsLinkCheckingFileStore(fileStore types.FileStore) types.LinkCheckingFileStore {
	linkCheckingFileStore, canCheckLinks := fileStore.(types.LinkCheckingFileStore)
	if canCheckLinks {
		return linkCheckingFileStore
	}
	return noLinksFileStore{FileStore: fileStore}
}

// noLinksFileStore is a FileStore that holds no symbolic links.
type noLinksFileStore struct {
	types.FileStore
}

// IsSymbolicLink always reports no link.
func (noLinksFileStore) IsSymbolicLink(string) (bool, error) {
	return false, nil
}
