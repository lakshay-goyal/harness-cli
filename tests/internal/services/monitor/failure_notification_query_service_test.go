package monitor_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// postRunQueryWorld is a real query service on a memory store that can fail chosen paths.
type postRunQueryWorld struct {
	memoryStore            *storage.MemoryFileStore
	failingStore           *postRunPathFailingFileStore
	notificationRepository types.NotificationRepository
	logBuffer              *bytes.Buffer
	service                types.FailureNotificationQueryService
}

// postRunNewQueryWorld builds the query service; configure may set which paths fail (nil sets none).
func postRunNewQueryWorld(t *testing.T, configure func(store *postRunPathFailingFileStore)) *postRunQueryWorld {
	t.Helper()

	memoryStore := storage.NewMemoryFileStore()
	failingStore := &postRunPathFailingFileStore{FileStore: memoryStore}
	if configure != nil {
		configure(failingStore)
	}
	logger, logBuffer := postRunLogger()
	notificationRepository := monitorrepositories.NewNotificationRepository(failingStore)
	service, err := monitor.NewFailureNotificationQueryService(notificationRepository, logger)
	if err != nil {
		t.Fatalf("arrange: %v", err)
	}
	return &postRunQueryWorld{
		memoryStore:            memoryStore,
		failingStore:           failingStore,
		notificationRepository: notificationRepository,
		logBuffer:              logBuffer,
		service:                service,
	}
}

// postRunSeed appends count notifications keyed auth_error:run-NN.
func postRunSeed(t *testing.T, world *postRunQueryWorld, count int) {
	t.Helper()

	for index := 1; index <= count; index++ {
		notification := monitormodels.Notification{
			SchemaVersion: monitormodels.CurrentNotificationSchemaVersion,
			Key:           fmt.Sprintf("auth_error:run-%02d", index),
			Event:         monitormodels.NotificationEventAuthError,
			Channel:       "email",
			Delivery:      monitormodels.NotificationDeliveryLocalFile,
			RunID:         fmt.Sprintf("run-%02d", index),
			At:            testutil.FixedTime,
			Message:       fmt.Sprintf("message %d", index),
		}
		if err := world.notificationRepository.AppendNotification(notification); err != nil {
			t.Fatalf("arrange: could not append: %v", err)
		}
	}
}

// postRunSeenCountInFile reads the marker through the repository.
func postRunSeenCountInFile(t *testing.T, world *postRunQueryWorld) int {
	t.Helper()

	seenCount, err := world.notificationRepository.FindSeenCount()
	if err != nil {
		t.Fatalf("could not read the marker: %v", err)
	}
	return seenCount
}

// T22 (R20, R21, R22; E29-E34; finder E-A48..E-A52): unseen notifications come back once, in file order, at most 20,
// and are marked seen.
func TestTakeUnseenNotificationsReturnsNewLinesOnceAndMarksThemSeen(t *testing.T) {
	t.Run("E29 two unseen once, then nothing and no write", func(t *testing.T) {
		world := postRunNewQueryWorld(t, nil)
		postRunSeed(t, world, 2)

		first, firstError := world.service.TakeUnseenNotifications(context.Background())
		writesAfterFirst := world.failingStore.writeCalls[postRunSeenFile]
		second, secondError := world.service.TakeUnseenNotifications(context.Background())

		if firstError != nil || secondError != nil {
			t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
		}
		if len(first) != 2 || first[0].Key != "auth_error:run-01" || first[1].Key != "auth_error:run-02" {
			t.Errorf("expected both notices in file order, got %+v", first)
		}
		if len(second) != 0 {
			t.Errorf("expected nothing the second time, got %+v", second)
		}
		if writesAfterFirst != 1 || world.failingStore.writeCalls[postRunSeenFile] != 1 {
			t.Errorf("expected exactly one marker write in total, got %d then %d", writesAfterFirst, world.failingStore.writeCalls[postRunSeenFile])
		}
		if postRunSeenCountInFile(t, world) != 2 {
			t.Errorf("expected seen_count 2")
		}
	})

	t.Run("no notifications file writes no marker", func(t *testing.T) {
		world := postRunNewQueryWorld(t, nil)

		notices, err := world.service.TakeUnseenNotifications(context.Background())

		if err != nil || len(notices) != 0 {
			t.Errorf("expected nothing and no error, got %+v and %v", notices, err)
		}
		if exists, _ := world.memoryStore.FileExists(postRunSeenFile); exists || len(world.failingStore.writeCalls) != 0 {
			t.Errorf("expected no marker and no write")
		}
	})

	t.Run("E30 limit of 20, then the rest", func(t *testing.T) {
		world := postRunNewQueryWorld(t, nil)
		postRunSeed(t, world, 25)

		first, _ := world.service.TakeUnseenNotifications(context.Background())
		seenAfterFirst := postRunSeenCountInFile(t, world)
		second, _ := world.service.TakeUnseenNotifications(context.Background())

		if len(first) != monitor.MaxUnseenNotificationsShown || first[19].Key != "auth_error:run-20" || seenAfterFirst != 20 {
			t.Errorf("expected the first 20 and seen_count 20, got %d notices and %d", len(first), seenAfterFirst)
		}
		if len(second) != 5 || second[0].Key != "auth_error:run-21" || postRunSeenCountInFile(t, world) != 25 {
			t.Errorf("expected the last 5 and seen_count 25, got %d notices", len(second))
		}
	})

	t.Run("E31 a marker larger than the file", func(t *testing.T) {
		world := postRunNewQueryWorld(t, nil)
		postRunSeed(t, world, 3)
		if err := world.notificationRepository.SaveSeenCount(5); err != nil {
			t.Fatalf("arrange: %v", err)
		}

		notices, err := world.service.TakeUnseenNotifications(context.Background())

		if err != nil || len(notices) != 0 {
			t.Errorf("expected no notices and no error, got %+v and %v", notices, err)
		}
		if len(postRunLogLinesWith(world.logBuffer, "level=WARN")) != 1 {
			t.Errorf("expected one Warn line, got:\n%s", world.logBuffer.String())
		}
		if postRunSeenCountInFile(t, world) != 3 {
			t.Errorf("expected the marker rewritten to 3")
		}
	})

	t.Run("E32 a corrupt marker shows everything and is rewritten", func(t *testing.T) {
		world := postRunNewQueryWorld(t, nil)
		postRunSeed(t, world, 3)
		if err := world.memoryStore.WriteFile(postRunSeenFile, []byte("not json")); err != nil {
			t.Fatalf("arrange: %v", err)
		}

		notices, err := world.service.TakeUnseenNotifications(context.Background())

		if err != nil || len(notices) != 3 {
			t.Errorf("expected all 3 notices and no error, got %d and %v", len(notices), err)
		}
		if len(postRunLogLinesWith(world.logBuffer, "level=WARN")) != 1 {
			t.Errorf("expected one Warn line, got:\n%s", world.logBuffer.String())
		}
		if postRunSeenCountInFile(t, world) != 3 {
			t.Errorf("expected the marker rewritten to 3")
		}
	})

	t.Run("E32 a corrupt marker with nothing to show is still rewritten", func(t *testing.T) {
		world := postRunNewQueryWorld(t, nil)
		if err := world.memoryStore.WriteFile(postRunSeenFile, []byte("not json")); err != nil {
			t.Fatalf("arrange: %v", err)
		}

		notices, err := world.service.TakeUnseenNotifications(context.Background())

		if err != nil || len(notices) != 0 {
			t.Errorf("expected nothing and no error, got %+v and %v", notices, err)
		}
		if postRunSeenCountInFile(t, world) != 0 {
			t.Errorf("expected the marker rewritten to a valid count")
		}
	})

	t.Run("E33 a failing marker save still returns the notices", func(t *testing.T) {
		world := postRunNewQueryWorld(t, func(store *postRunPathFailingFileStore) {
			store.failWritePath = postRunSeenFile
		})
		postRunSeed(t, world, 2)

		notices, err := world.service.TakeUnseenNotifications(context.Background())

		var savingError *monitorerrors.ErrSavingNotificationSeen
		if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Fatalf("expected ErrSavingNotificationSeen wrapping the disk error, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || savingError.ErrorCode() != "notification_seen_save_failed" {
			t.Errorf("expected exit 1 and its code, got %d and %q", sharederrors.ExitCodeFor(err), savingError.ErrorCode())
		}
		if !strings.HasPrefix(err.Error(), "could not write notifications_seen.json: ") {
			t.Errorf("unexpected message %q", err.Error())
		}
		if len(notices) != 2 {
			t.Errorf("expected the 2 notices anyway, got %+v", notices)
		}
		if len(postRunLogLinesWith(world.logBuffer, "level=WARN")) != 1 {
			t.Errorf("expected one Warn line, got:\n%s", world.logBuffer.String())
		}
	})

	t.Run("E34 a corrupt log returns the error and leaves the marker alone", func(t *testing.T) {
		world := postRunNewQueryWorld(t, nil)
		postRunSeed(t, world, 1)
		if err := world.memoryStore.AppendFile(postRunNotificationsFile, []byte("not json\n")); err != nil {
			t.Fatalf("arrange: %v", err)
		}

		notices, err := world.service.TakeUnseenNotifications(context.Background())

		var corruptError *monitorerrors.ErrNotificationLogCorrupt
		if !errors.As(err, &corruptError) || corruptError.Line != 2 {
			t.Fatalf("expected ErrNotificationLogCorrupt for line 2, got %v", err)
		}
		if len(notices) != 0 || len(world.failingStore.writeCalls) != 0 {
			t.Errorf("expected no notices and no marker write, got %+v and %v", notices, world.failingStore.writeCalls)
		}
	})

	t.Run("an unreadable log is a load error and saves nothing", func(t *testing.T) {
		world := postRunNewQueryWorld(t, func(store *postRunPathFailingFileStore) {
			store.failReadPath = postRunNotificationsFile
		})

		_, err := world.service.TakeUnseenNotifications(context.Background())

		var loadError *monitorerrors.ErrLoadingFailureNotificationInput
		if !errors.As(err, &loadError) || len(world.failingStore.writeCalls) != 0 {
			t.Errorf("expected ErrLoadingFailureNotificationInput and no write, got %v", err)
		}
	})

	t.Run("a negative marker count is corrupt and everything is shown", func(t *testing.T) {
		world := postRunNewQueryWorld(t, nil)
		postRunSeed(t, world, 2)
		if err := world.memoryStore.WriteFile(postRunSeenFile, []byte(`{"schema_version": 1, "seen_count": -3}`)); err != nil {
			t.Fatalf("arrange: %v", err)
		}

		notices, err := world.service.TakeUnseenNotifications(context.Background())

		if err != nil || len(notices) != 2 {
			t.Errorf("expected both notices, got %d and %v", len(notices), err)
		}
	})
}
