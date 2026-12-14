package monitorrepositories_test

import (
	"errors"
	"strings"
	"testing"

	monitorrepositories "harness_cli/internal/repositories/monitorrepositories"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// T21 (R19): a missing marker is 0; save then find round trips; the file is 2-space JSON with a final newline;
// bad JSON, a wrong or missing version and a negative count are ErrNotificationSeenCorrupt (exit 1); a failing
// store fails the save.
func TestNotificationRepositoryKeepsTheSeenCount(t *testing.T) {
	t.Run("missing marker is zero", func(t *testing.T) {
		seenCount, err := monitorrepositories.NewNotificationRepository(storage.NewMemoryFileStore()).FindSeenCount()

		if err != nil || seenCount != 0 {
			t.Errorf("expected 0 and no error, got %d and %v", seenCount, err)
		}
	})

	t.Run("save then find, with the documented file text", func(t *testing.T) {
		countingStore := &postRunCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
		notificationRepository := monitorrepositories.NewNotificationRepository(countingStore)

		saveError := notificationRepository.SaveSeenCount(2)
		seenCount, findError := notificationRepository.FindSeenCount()

		if saveError != nil || findError != nil || seenCount != 2 {
			t.Fatalf("expected 2 back, got %d (%v, %v)", seenCount, saveError, findError)
		}
		data, _ := countingStore.ReadFile("notifications_seen.json")
		expectedText := "{\n  \"schema_version\": 1,\n  \"seen_count\": 2\n}\n"
		if string(data) != expectedText {
			t.Errorf("expected %q, got %q", expectedText, data)
		}
		if countingStore.writeCalls != 1 || countingStore.appendCalls != 0 {
			t.Errorf("expected one WriteFile and no AppendFile, got %d and %d", countingStore.writeCalls, countingStore.appendCalls)
		}
	})

	corruptContents := map[string]string{
		"bad json":           "not json",
		"wrong version":      `{"schema_version": 2, "seen_count": 1}`,
		"missing version":    `{"seen_count": 1}`,
		"negative count":     `{"schema_version": 1, "seen_count": -1}`,
		"empty file":         "",
		"array instead":      "[1]",
		"count is not a int": `{"schema_version": 1, "seen_count": "two"}`,
	}
	for name, content := range corruptContents {
		t.Run("corrupt: "+name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			if err := memoryStore.WriteFile("notifications_seen.json", []byte(content)); err != nil {
				t.Fatalf("arrange: %v", err)
			}

			_, err := monitorrepositories.NewNotificationRepository(memoryStore).FindSeenCount()

			var corruptError *monitorerrors.ErrNotificationSeenCorrupt
			if !errors.As(err, &corruptError) {
				t.Fatalf("expected ErrNotificationSeenCorrupt, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || corruptError.ErrorCode() != "notification_seen_corrupt" {
				t.Errorf("expected exit 1 and code notification_seen_corrupt, got %d and %q", sharederrors.ExitCodeFor(err), corruptError.ErrorCode())
			}
			if !strings.HasPrefix(err.Error(), "notifications_seen.json is corrupt: ") {
				t.Errorf("unexpected message %q", err.Error())
			}
		})
	}

	t.Run("failing store fails the save", func(t *testing.T) {
		saveError := monitorrepositories.NewNotificationRepository(testutil.FailingFileStore{}).SaveSeenCount(1)

		if !errors.Is(saveError, testutil.ErrDiskFull) {
			t.Errorf("expected the raw disk-full error, got %v", saveError)
		}
	})
}
