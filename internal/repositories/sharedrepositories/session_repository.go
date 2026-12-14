package sharedrepositories

import (
	"encoding/json"
	"path"

	"harness_cli/internal/types"
)

// sessionsDirectory holds one record per agent session inside the forge folder.
const sessionsDirectory = "sessions"

// sessionFileExtension ends every session record's file name.
const sessionFileExtension = ".json"

type sessionRepository struct {
	fileStore types.FileStore
}

// NewSessionRepository creates a SessionRepository on top of any FileStore.
func NewSessionRepository(fileStore types.FileStore) types.SessionRepository {
	return &sessionRepository{fileStore: fileStore}
}

// SaveSession writes the record as pretty JSON to sessions/<session-id>.json.
func (repository *sessionRepository) SaveSession(record *types.SessionRecord) error {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(sessionFilePath(record.SessionID), data)
}

// FindSession reads and decodes sessions/<session-id>.json.
func (repository *sessionRepository) FindSession(sessionID string) (*types.SessionRecord, error) {
	data, err := repository.fileStore.ReadFile(sessionFilePath(sessionID))
	if err != nil {
		return nil, err
	}

	var record types.SessionRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, err
	}
	return &record, nil
}

// sessionFilePath is the path of one session's record inside the forge folder.
func sessionFilePath(sessionID string) string {
	return path.Join(sessionsDirectory, sessionID+sessionFileExtension)
}
