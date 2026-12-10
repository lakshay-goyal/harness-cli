package sharedrepositories

import (
	"encoding/json"
	"path"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/storage"
)

// sessionsDirectory holds one record per agent session inside the forge folder.
const sessionsDirectory = "sessions"

// sessionFileExtension ends every session record's file name.
const sessionFileExtension = ".json"

// SessionRepository saves and loads sessions/<session-id>.json (pretty JSON, atomic WriteFile).
// It takes ids the service has already checked, so an id never escapes sessions/.
type SessionRepository interface {
	SaveSession(record *coreadapters.SessionRecord) error
	// FindSession returns the saved record; a missing one is an error matching fs.ErrNotExist.
	FindSession(sessionID string) (*coreadapters.SessionRecord, error)
}

type sessionRepository struct {
	fileStore storage.FileStore
}

// NewSessionRepository creates a SessionRepository on top of any FileStore.
func NewSessionRepository(fileStore storage.FileStore) SessionRepository {
	return &sessionRepository{fileStore: fileStore}
}

// SaveSession writes the record as pretty JSON to sessions/<session-id>.json.
func (repository *sessionRepository) SaveSession(record *coreadapters.SessionRecord) error {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(sessionFilePath(record.SessionID), data)
}

// FindSession reads and decodes sessions/<session-id>.json.
func (repository *sessionRepository) FindSession(sessionID string) (*coreadapters.SessionRecord, error) {
	data, err := repository.fileStore.ReadFile(sessionFilePath(sessionID))
	if err != nil {
		return nil, err
	}

	var record coreadapters.SessionRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, err
	}
	return &record, nil
}

// sessionFilePath is the path of one session's record inside the forge folder.
func sessionFilePath(sessionID string) string {
	return path.Join(sessionsDirectory, sessionID+sessionFileExtension)
}
