package storage

import "errors"

// ErrNotDirectory is returned when ListFiles is given the path of a file instead of a folder.
var ErrNotDirectory = errors.New("storage: path is a file, not a folder")

// ErrIsDirectory is returned when DeleteFile is given the path of a folder instead of a file.
var ErrIsDirectory = errors.New("storage: path is a folder, not a file")

// TemporaryFileSuffix ends the name of the file LocalFileStore.WriteFile writes before renaming it.
// ListFiles skips names with this suffix, so a file left behind by a crash is never listed.
const TemporaryFileSuffix = ".tmp"

// ErrSecretWritesNotSupported is returned by the WriteSecretFile of a store that cannot set file modes.
var ErrSecretWritesNotSupported = errors.New("storage: this store cannot write owner-only files")

// ErrNotInsideStore is returned when DeleteFolder is given the root folder itself or a path that leaves it, also
// through a link.
var ErrNotInsideStore = errors.New("storage: path is not a folder inside the store")
