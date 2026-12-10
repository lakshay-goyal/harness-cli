package monitorrepositories

import (
	"encoding/json"
	"errors"
	"io/fs"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/monitormodels"
)

// The reasons ErrNotificationSeenCorrupt gives.
const (
	notificationSeenVersionReason  = "schema_version is missing or not 1"
	notificationSeenNegativeReason = "seen_count is negative"
)

// notificationSeenFile is the text of notifications_seen.json.
type notificationSeenFile struct {
	SchemaVersion int `json:"schema_version"`
	SeenCount     int `json:"seen_count"`
}

// FindSeenCount reads the marker. A missing file means nothing was seen yet.
func (repository *notificationRepository) FindSeenCount() (int, error) {
	data, err := repository.fileStore.ReadFile(notificationsSeenFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}

	var seenFile notificationSeenFile
	if err := json.Unmarshal(data, &seenFile); err != nil {
		return 0, monitorerrors.NewErrNotificationSeenCorrupt(err.Error())
	}
	if seenFile.SchemaVersion != monitormodels.CurrentNotificationSchemaVersion {
		return 0, monitorerrors.NewErrNotificationSeenCorrupt(notificationSeenVersionReason)
	}
	if seenFile.SeenCount < 0 {
		return 0, monitorerrors.NewErrNotificationSeenCorrupt(notificationSeenNegativeReason)
	}
	return seenFile.SeenCount, nil
}

// SaveSeenCount writes the marker with 2-space indent and a final newline.
func (repository *notificationRepository) SaveSeenCount(count int) error {
	seenFile := notificationSeenFile{SchemaVersion: monitormodels.CurrentNotificationSchemaVersion, SeenCount: count}
	data, err := json.MarshalIndent(seenFile, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(notificationsSeenFileName, append(data, '\n'))
}
