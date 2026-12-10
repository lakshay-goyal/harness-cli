package monitorrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/storage"
)

// The files of the failure notifications inside the forge folder (06-contracts.md §2, S81 D06).
const (
	notificationsFileName     = "notifications.jsonl"
	notificationsSeenFileName = "notifications_seen.json"
)

// The reasons ErrNotificationLogCorrupt gives for a line that is not a valid notification.
const (
	notificationLineBlankReason          = "the line is blank"
	notificationLineVersionUnknownReason = "schema_version is missing or not 1"
)

// NotificationRepository appends and lists failure notifications, and keeps the "seen" counter.
type NotificationRepository interface {
	// AppendNotification writes one compact JSON line with one AppendFile call.
	AppendNotification(notification monitormodels.Notification) error
	// ListNotifications returns the lines in file order. A missing file is an empty, non-nil list; a bad line is
	// ErrNotificationLogCorrupt naming its 1-based line number.
	ListNotifications() ([]monitormodels.Notification, error)
	// FindSeenCount returns how many notifications the user has seen; 0 when the marker is missing.
	FindSeenCount() (int, error)
	// SaveSeenCount writes the marker atomically.
	SaveSeenCount(count int) error
}

type notificationRepository struct {
	fileStore storage.FileStore
}

// NewNotificationRepository builds the repository on the Forge folder store.
func NewNotificationRepository(fileStore storage.FileStore) NotificationRepository {
	return &notificationRepository{fileStore: fileStore}
}

// AppendNotification encodes the notification and appends it. The encoder ends the line with "\n", and JSON
// escapes newlines inside text, so one notification is always exactly one line.
func (repository *notificationRepository) AppendNotification(notification monitormodels.Notification) error {
	var line bytes.Buffer
	encoder := json.NewEncoder(&line)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(notification); err != nil {
		return err
	}
	return repository.fileStore.AppendFile(notificationsFileName, line.Bytes())
}

// ListNotifications reads the whole log. A blank line anywhere is corrupt, because the repository never writes one.
func (repository *notificationRepository) ListNotifications() ([]monitormodels.Notification, error) {
	data, err := repository.fileStore.ReadFile(notificationsFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return []monitormodels.Notification{}, nil
	}
	if err != nil {
		return nil, err
	}

	notifications := []monitormodels.Notification{}
	if len(data) == 0 {
		return notifications, nil
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	for index, line := range lines {
		notification, err := decodeNotificationLine(index+1, line)
		if err != nil {
			return nil, err
		}
		notifications = append(notifications, notification)
	}
	return notifications, nil
}

// decodeNotificationLine turns one line into a notification and checks it is a version 1 notification.
func decodeNotificationLine(lineNumber int, line []byte) (monitormodels.Notification, error) {
	if len(bytes.TrimSpace(line)) == 0 {
		return monitormodels.Notification{}, monitorerrors.NewErrNotificationLogCorrupt(lineNumber, notificationLineBlankReason)
	}
	var notification monitormodels.Notification
	if err := json.Unmarshal(line, &notification); err != nil {
		return monitormodels.Notification{}, monitorerrors.NewErrNotificationLogCorrupt(lineNumber, err.Error())
	}
	if notification.SchemaVersion != monitormodels.CurrentNotificationSchemaVersion {
		return monitormodels.Notification{}, monitorerrors.NewErrNotificationLogCorrupt(lineNumber, notificationLineVersionUnknownReason)
	}
	return notification, nil
}
