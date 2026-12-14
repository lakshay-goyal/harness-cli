package monitorrepositories_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	monitorrepositories "harness_cli/internal/repositories/monitorrepositories"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// postRunNotificationExampleLines are the two §4.1 example lines of notifications.jsonl, byte for byte.
const postRunNotificationExampleLines = `{"schema_version":1,"key":"3_consecutive_failures:run-20261209T010000-a1b2c3","event":"3_consecutive_failures","channel":"email","delivery":"local_file","run_id":"run-20261209T030000-d4e5f6","spec_hash":"9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3","at":"2026-12-09T03:05:00Z","message":"3 production runs in a row failed since run-20261209T010000-a1b2c3; latest run-20261209T030000-d4e5f6"}
{"schema_version":1,"key":"auth_error:run-20261209T030000-d4e5f6","event":"auth_error","channel":"email","delivery":"local_file","run_id":"run-20261209T030000-d4e5f6","at":"2026-12-09T03:05:00Z","message":"credentials stopped working in run-20261209T030000-d4e5f6 (unauthorized); re-authenticate the connector"}
`

// postRunNotificationExamples are the two §4.1 example notifications as models.
func postRunNotificationExamples() []monitormodels.Notification {
	noticeTime := time.Date(2026, 12, 9, 3, 5, 0, 0, time.UTC)
	return []monitormodels.Notification{
		{
			SchemaVersion: monitormodels.CurrentNotificationSchemaVersion,
			Key:           "3_consecutive_failures:run-20261209T010000-a1b2c3",
			Event:         monitormodels.NotificationEventConsecutiveFailures,
			Channel:       "email",
			Delivery:      monitormodels.NotificationDeliveryLocalFile,
			RunID:         "run-20261209T030000-d4e5f6",
			SpecHash:      "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3",
			At:            noticeTime,
			Message:       "3 production runs in a row failed since run-20261209T010000-a1b2c3; latest run-20261209T030000-d4e5f6",
		},
		{
			SchemaVersion: monitormodels.CurrentNotificationSchemaVersion,
			Key:           "auth_error:run-20261209T030000-d4e5f6",
			Event:         monitormodels.NotificationEventAuthError,
			Channel:       "email",
			Delivery:      monitormodels.NotificationDeliveryLocalFile,
			RunID:         "run-20261209T030000-d4e5f6",
			At:            noticeTime,
			Message:       "credentials stopped working in run-20261209T030000-d4e5f6 (unauthorized); re-authenticate the connector",
		},
	}
}

// postRunCountingFileStore is a memory store that counts AppendFile and WriteFile calls.
type postRunCountingFileStore struct {
	*storage.MemoryFileStore
	appendCalls int
	writeCalls  int
}

// AppendFile counts the call and appends to the memory store.
func (store *postRunCountingFileStore) AppendFile(relativePath string, data []byte) error {
	store.appendCalls++
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// WriteFile counts the call and writes to the memory store.
func (store *postRunCountingFileStore) WriteFile(relativePath string, data []byte) error {
	store.writeCalls++
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// T01 (R14): the §4.1 lines round trip byte for byte, one AppendFile call each, HTML escaping off, and a missing
// file is an empty, non-nil list.
func TestNotificationRepositoryAppendsAndListsInOrder(t *testing.T) {
	t.Run("example lines round trip", func(t *testing.T) {
		countingStore := &postRunCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
		notificationRepository := monitorrepositories.NewNotificationRepository(countingStore)

		for _, notification := range postRunNotificationExamples() {
			if err := notificationRepository.AppendNotification(notification); err != nil {
				t.Fatalf("expected the append to work, got %v", err)
			}
		}
		listedNotifications, listError := notificationRepository.ListNotifications()

		data, readError := countingStore.ReadFile("notifications.jsonl")
		if readError != nil {
			t.Fatalf("expected notifications.jsonl to exist, got %v", readError)
		}
		if string(data) != postRunNotificationExampleLines {
			t.Errorf("expected the §4.1 lines byte for byte, got:\n%s", data)
		}
		if countingStore.appendCalls != 2 || countingStore.writeCalls != 0 {
			t.Errorf("expected 2 AppendFile calls and no WriteFile, got %d and %d", countingStore.appendCalls, countingStore.writeCalls)
		}
		if listError != nil {
			t.Fatalf("expected no list error, got %v", listError)
		}
		if !reflect.DeepEqual(listedNotifications, postRunNotificationExamples()) {
			t.Errorf("expected the notifications back in file order, got %+v", listedNotifications)
		}
	})

	t.Run("html escaping is off and one line per notification", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		notification := postRunNotificationExamples()[1]
		notification.Message = "cost <budget> & rising\nsecond line"

		appendError := monitorrepositories.NewNotificationRepository(memoryStore).AppendNotification(notification)

		data, _ := memoryStore.ReadFile("notifications.jsonl")
		if appendError != nil || !strings.Contains(string(data), `"message":"cost <budget> & rising\nsecond line"`) {
			t.Errorf("expected the message without HTML escaping, got %s (%v)", data, appendError)
		}
		if strings.Count(string(data), "\n") != 1 || !strings.HasSuffix(string(data), "}\n") {
			t.Errorf("expected exactly one compact line, got %q", data)
		}
	})

	t.Run("missing file", func(t *testing.T) {
		notificationRepository := monitorrepositories.NewNotificationRepository(storage.NewMemoryFileStore())

		listedNotifications, err := notificationRepository.ListNotifications()

		if err != nil {
			t.Fatalf("expected no error for a missing notifications.jsonl, got %v", err)
		}
		if listedNotifications == nil || len(listedNotifications) != 0 {
			t.Errorf("expected an empty, non-nil list, got %#v", listedNotifications)
		}
	})
}

// T02 (R14, E21): a blank line, a non-JSON line, an array, a wrong or missing version and a truncated last line are
// ErrNotificationLogCorrupt naming the 1-based line (exit 1); store errors come back raw.
func TestNotificationRepositoryRejectsCorruptLines(t *testing.T) {
	validLines := strings.Split(strings.TrimSuffix(postRunNotificationExampleLines, "\n"), "\n")
	testCases := []struct {
		name         string
		fileContent  string
		expectedLine int
	}{
		{name: "blank line in the middle", fileContent: validLines[0] + "\n\n" + validLines[1] + "\n", expectedLine: 2},
		{name: "line 2 is not JSON", fileContent: validLines[0] + "\nnot json at all\n", expectedLine: 2},
		{name: "array instead of object", fileContent: "[1,2,3]\n", expectedLine: 1},
		{name: "version 2", fileContent: strings.Replace(validLines[0], `"schema_version":1`, `"schema_version":2`, 1) + "\n", expectedLine: 1},
		{name: "version missing", fileContent: `{"key":"auth_error:run-1","event":"auth_error"}` + "\n", expectedLine: 1},
		{name: "truncated last line", fileContent: validLines[0] + "\n" + `{"schema_version":1,"key":"auth_error:run`, expectedLine: 2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			if err := memoryStore.WriteFile("notifications.jsonl", []byte(testCase.fileContent)); err != nil {
				t.Fatalf("arrange: %v", err)
			}

			_, err := monitorrepositories.NewNotificationRepository(memoryStore).ListNotifications()

			var corruptError *monitorerrors.ErrNotificationLogCorrupt
			if !errors.As(err, &corruptError) {
				t.Fatalf("expected ErrNotificationLogCorrupt, got %v", err)
			}
			if corruptError.Line != testCase.expectedLine {
				t.Errorf("expected line %d, got %d", testCase.expectedLine, corruptError.Line)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || corruptError.ErrorCode() != "notification_log_corrupt" {
				t.Errorf("expected exit 1 and code notification_log_corrupt, got %d and %q", sharederrors.ExitCodeFor(err), corruptError.ErrorCode())
			}
			expectedPrefix := fmt.Sprintf("notifications.jsonl line %d is corrupt: ", testCase.expectedLine)
			if !strings.HasPrefix(err.Error(), expectedPrefix) {
				t.Errorf("expected the message to start with %q, got %q", expectedPrefix, err.Error())
			}
		})
	}

	t.Run("store errors are returned raw", func(t *testing.T) {
		notificationRepository := monitorrepositories.NewNotificationRepository(testutil.FailingFileStore{})

		appendError := notificationRepository.AppendNotification(postRunNotificationExamples()[0])
		_, listError := notificationRepository.ListNotifications()

		if !errors.Is(appendError, testutil.ErrDiskFull) || !errors.Is(listError, testutil.ErrDiskFull) {
			t.Errorf("expected the raw disk-full error from both calls, got %v and %v", appendError, listError)
		}
	})
}
