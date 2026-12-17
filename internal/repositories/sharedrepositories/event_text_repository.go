package sharedrepositories

import (
	"io/fs"
	"path"
	"strings"

	"harness_cli/internal/types"
)

// eventTextFolderFormat and eventTextFileFormat are where a full text of a run is saved.
const (
	runsDirectory       = "runs"
	runTextsFolder      = "texts"
	eventTextFileSuffix = ".txt"
	textHashCharacters  = 64
)

type eventTextRepository struct {
	fileStore types.FileStore
}

// NewEventTextRepository saves the full text of a long event once per run and hash.
func NewEventTextRepository(fileStore types.FileStore) types.EventTextRepository {
	return &eventTextRepository{fileStore: fileStore}
}

// SaveEventText writes runs/<run-id>/texts/<hash>.txt. A run id or hash that could leave that folder is refused
// before anything is written.
func (repository *eventTextRepository) SaveEventText(runID string, hash string, text string) error {
	if !isSafeEventTextRunID(runID) {
		return &fs.PathError{Op: "save event text", Path: runID, Err: fs.ErrInvalid}
	}
	if !isSafeEventTextHash(hash) {
		return &fs.PathError{Op: "save event text", Path: hash, Err: fs.ErrInvalid}
	}
	textPath := path.Join(runsDirectory, runID, runTextsFolder, hash+eventTextFileSuffix)
	return repository.fileStore.WriteFile(textPath, []byte(text))
}

// isSafeEventTextRunID reports whether runID names one folder directly inside runs/.
func isSafeEventTextRunID(runID string) bool {
	if runID == "" || runID == "." || runID == ".." {
		return false
	}
	return !strings.ContainsAny(runID, `/\`)
}

// isSafeEventTextHash reports whether hash is a lowercase SHA-256 hex string, so it names one file in texts/.
func isSafeEventTextHash(hash string) bool {
	if len(hash) != textHashCharacters {
		return false
	}
	for _, character := range hash {
		isDigit := character >= '0' && character <= '9'
		isLowerHex := character >= 'a' && character <= 'f'
		if !isDigit && !isLowerHex {
			return false
		}
	}
	return true
}
