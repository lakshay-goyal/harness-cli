package monitor_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// postRunNotify calls NotifyAfterRun with a request.
func postRunNotify(harness *postRunHarness, outcome deploymodels.RunOutcome, report *monitormodels.MonitorReport) (monitor.FailureNotificationResult, error) {
	return harness.service.NotifyAfterRun(context.Background(), monitor.FailureNotificationRequest{Outcome: outcome, Report: report})
}

// postRunFailingStore returns a wrapper that builds the given path-failing store around the memory store.
func postRunFailingStore(configure func(store *postRunPathFailingFileStore)) func(storage.FileStore) storage.FileStore {
	return func(inner storage.FileStore) storage.FileStore {
		failingStore := &postRunPathFailingFileStore{FileStore: inner}
		configure(failingStore)
		return failingStore
	}
}

// T10 (R17, R27, E25; finder E-A14, E-A15): a nil dependency, the clock included, is
// ErrPostRunMonitorsMisconfigured naming it; so is a nil repository or logger of the query service.
func TestNewFailureNotificationServiceRejectsNilDependencies(t *testing.T) {
	logger, _ := postRunLogger()
	memoryStore := storage.NewMemoryFileStore()
	validDependencies := func() monitor.FailureNotificationDependencies {
		return monitor.FailureNotificationDependencies{
			IntentRepository:       intakerepositories.NewIntentRepository(memoryStore),
			RunRepository:          deployrepositories.NewRunRepository(memoryStore),
			NotificationRepository: monitorrepositories.NewNotificationRepository(memoryStore),
			Clock:                  testutil.FixedClock(),
			Logger:                 logger,
		}
	}
	testCases := []struct {
		name            string
		change          func(dependencies *monitor.FailureNotificationDependencies)
		expectedSetting string
	}{
		{"intent repository", func(d *monitor.FailureNotificationDependencies) { d.IntentRepository = nil }, "IntentRepository"},
		{"run repository", func(d *monitor.FailureNotificationDependencies) { d.RunRepository = nil }, "RunRepository"},
		{"notification repository", func(d *monitor.FailureNotificationDependencies) { d.NotificationRepository = nil }, "NotificationRepository"},
		{"clock", func(d *monitor.FailureNotificationDependencies) { d.Clock = nil }, "Clock"},
		{"logger", func(d *monitor.FailureNotificationDependencies) { d.Logger = nil }, "Logger"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dependencies := validDependencies()
			testCase.change(&dependencies)

			service, err := monitor.NewFailureNotificationService(dependencies)

			var misconfigured *monitorerrors.ErrPostRunMonitorsMisconfigured
			if !errors.As(err, &misconfigured) || service != nil {
				t.Fatalf("expected ErrPostRunMonitorsMisconfigured and no service, got %v", err)
			}
			if misconfigured.Setting != testCase.expectedSetting {
				t.Errorf("expected the error to name %q, got %q", testCase.expectedSetting, misconfigured.Setting)
			}
		})
	}

	t.Run("a full set of dependencies works", func(t *testing.T) {
		service, err := monitor.NewFailureNotificationService(validDependencies())

		if err != nil || service == nil {
			t.Errorf("expected a service, got %v", err)
		}
	})

	t.Run("query service arguments", func(t *testing.T) {
		notificationRepository := monitorrepositories.NewNotificationRepository(memoryStore)

		_, repositoryError := monitor.NewFailureNotificationQueryService(nil, logger)
		_, loggerError := monitor.NewFailureNotificationQueryService(notificationRepository, nil)
		queryService, validError := monitor.NewFailureNotificationQueryService(notificationRepository, logger)

		var misconfigured *monitorerrors.ErrPostRunMonitorsMisconfigured
		if !errors.As(repositoryError, &misconfigured) || misconfigured.Setting != "notificationRepository" {
			t.Errorf("expected the error to name notificationRepository, got %v", repositoryError)
		}
		if !errors.As(loggerError, &misconfigured) || misconfigured.Setting != "logger" {
			t.Errorf("expected the error to name logger, got %v", loggerError)
		}
		if validError != nil || queryService == nil {
			t.Errorf("expected a query service, got %v", validError)
		}
	})
}

// T11 (R07, E07, E08): a missing intent is an empty result with an Info line; a malformed or unreadable intent is
// ErrLoadingFailureNotificationInput naming intent.yaml (exit 1).
func TestNotifyAfterRunHandlesMissingAndBrokenIntent(t *testing.T) {
	failedOutcome := postRunFailedOutcome("run-a-01", "unauthorized")

	t.Run("missing intent", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, nil)

		result, err := postRunNotify(harness, failedOutcome, nil)

		if err != nil || len(result.Recorded) != 0 {
			t.Errorf("expected an empty result and no error, got %+v and %v", result, err)
		}
		if !strings.Contains(harness.logBuffer.String(), "no intent; failure policy not applied") || !strings.Contains(harness.logBuffer.String(), "level=INFO") {
			t.Errorf("expected the Info line, got:\n%s", harness.logBuffer.String())
		}
	})

	t.Run("malformed intent", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, nil)
		if err := harness.memoryStore.WriteFile("intent.yaml", []byte("goal: [unclosed\n")); err != nil {
			t.Fatalf("arrange: %v", err)
		}

		_, err := postRunNotify(harness, failedOutcome, nil)

		var loadError *monitorerrors.ErrLoadingFailureNotificationInput
		if !errors.As(err, &loadError) || loadError.Artifact != "intent.yaml" {
			t.Fatalf("expected ErrLoadingFailureNotificationInput naming intent.yaml, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || loadError.ErrorCode() != "failure_notification_input_load_failed" {
			t.Errorf("expected exit 1 and its code, got %d and %q", sharederrors.ExitCodeFor(err), loadError.ErrorCode())
		}
		if !strings.HasPrefix(err.Error(), "could not load intent.yaml for the failure policy: ") {
			t.Errorf("unexpected message %q", err.Error())
		}
	})

	t.Run("old schema intent", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, nil)
		if err := harness.memoryStore.WriteFile("intent.yaml", []byte("schema_version: 99\ngoal: old\n")); err != nil {
			t.Fatalf("arrange: %v", err)
		}

		_, err := postRunNotify(harness, failedOutcome, nil)

		var loadError *monitorerrors.ErrLoadingFailureNotificationInput
		if !errors.As(err, &loadError) {
			t.Errorf("expected ErrLoadingFailureNotificationInput, got %v", err)
		}
		var versionError *monitorerrors.ErrUnsupportedIntentVersion
		if !errors.As(err, &versionError) || versionError.Found != 99 || versionError.Supported != intakemodels.CurrentIntentSchemaVersion {
			t.Errorf("expected ErrUnsupportedIntentVersion for version 99 as the cause, got %v", err)
		}
	})

	t.Run("unreadable intent", func(t *testing.T) {
		harness := postRunNewHarness(t, func(inner storage.FileStore) storage.FileStore {
			return testutil.UnreadableIntentFileStore{FileStore: inner}
		}, nil)

		_, err := postRunNotify(harness, failedOutcome, nil)

		var loadError *monitorerrors.ErrLoadingFailureNotificationInput
		if !errors.As(err, &loadError) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected ErrLoadingFailureNotificationInput wrapping the read error, got %v", err)
		}
	})
}

// T12 (R08, E10, E11; finder E-A22..E-A24): an unsupported event is an Info line and writes nothing; a duplicate
// event is handled once.
func TestNotifyAfterRunIgnoresUnsupportedAndDuplicateEvents(t *testing.T) {
	failedOutcome := postRunFailedOutcome("run-a-01", "unauthorized")

	t.Run("slack_ping writes nothing", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy("slack_ping"))

		result, err := postRunNotify(harness, failedOutcome, nil)

		if err != nil || len(result.Recorded) != 0 {
			t.Errorf("expected nothing recorded and no error, got %+v and %v", result, err)
		}
		if exists, _ := harness.memoryStore.FileExists(postRunNotificationsFile); exists {
			t.Errorf("expected notifications.jsonl not to be created")
		}
		infoLines := postRunLogLinesWith(harness.logBuffer, "level=INFO", "unsupported failure policy event", "slack_ping")
		if len(infoLines) != 1 {
			t.Errorf("expected one Info line naming the event, got:\n%s", harness.logBuffer.String())
		}
	})

	t.Run("a generalised event is unsupported", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy("5_consecutive_failures"))
		postRunAppendIndex(t, harness,
			postRunIndexEntry("run-a-01", deploymodels.RunStatusFailed, postRunStart(1), "x"),
			postRunIndexEntry("run-b-02", deploymodels.RunStatusFailed, postRunStart(2), "x"),
			postRunIndexEntry("run-c-03", deploymodels.RunStatusFailed, postRunStart(3), "x"),
		)

		result, err := postRunNotify(harness, failedOutcome, nil)

		if err != nil || len(result.Recorded) != 0 {
			t.Errorf("expected nothing recorded, got %+v and %v", result, err)
		}
	})

	t.Run("duplicate event once", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy("auth_error", "auth_error"))

		result, err := postRunNotify(harness, failedOutcome, nil)

		if err != nil || len(result.Recorded) != 1 {
			t.Fatalf("expected one notification, got %+v and %v", result, err)
		}
		if len(postRunListNotifications(t, harness)) != 1 {
			t.Errorf("expected one line in the file")
		}
	})
}

// T13 (R09, R11, E09): an auth failure code gives the run-keyed line with the §4.2 message; other codes give none.
func TestNotifyAfterRunRecordsAuthErrorForAuthFailureRun(t *testing.T) {
	for _, errorCode := range []string{"unauthorized", "secret_missing"} {
		t.Run(errorCode, func(t *testing.T) {
			harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventAuthError, monitormodels.NotificationEventConsecutiveFailures))
			postRunAppendIndex(t, harness, postRunIndexEntry("run-a-01", deploymodels.RunStatusFailed, postRunStart(1), errorCode))

			result, err := postRunNotify(harness, postRunFailedOutcome("run-a-01", errorCode), nil)

			if err != nil || len(result.Recorded) != 1 {
				t.Fatalf("expected exactly one notification (no streak line), got %+v and %v", result, err)
			}
			expected := monitormodels.Notification{
				SchemaVersion: monitormodels.CurrentNotificationSchemaVersion,
				Key:           "auth_error:run-a-01",
				Event:         monitormodels.NotificationEventAuthError,
				Channel:       "email",
				Delivery:      monitormodels.NotificationDeliveryLocalFile,
				RunID:         "run-a-01",
				At:            testutil.FixedTime,
				Message:       "credentials stopped working in run-a-01 (" + errorCode + "); re-authenticate the connector",
			}
			if !reflect.DeepEqual(result.Recorded[0], expected) {
				t.Errorf("expected %+v, got %+v", expected, result.Recorded[0])
			}
			if !reflect.DeepEqual(postRunListNotifications(t, harness), []monitormodels.Notification{expected}) {
				t.Errorf("expected the same line in the file")
			}
		})
	}

	t.Run("runtime_exit_1 gives none", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventAuthError))

		result, err := postRunNotify(harness, postRunFailedOutcome("run-a-01", "runtime_exit_1"), nil)

		if err != nil || len(result.Recorded) != 0 {
			t.Errorf("expected no notification, got %+v and %v", result, err)
		}
	})
}

// T14 (R09, E18, E19): a tripped auth check gives the date-keyed line with the spec hash; with an auth failure run
// only the run-keyed line; a non-tripped check or no report gives none.
func TestNotifyAfterRunRecordsAuthErrorFromTrippedAuthCheck(t *testing.T) {
	t.Run("date-keyed line", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventAuthError))

		result, err := postRunNotify(harness, postRunFailedOutcome("run-a-01", "runtime_exit_1"), postRunReport(monitormodels.MonitorStatusTripped))

		if err != nil || len(result.Recorded) != 1 {
			t.Fatalf("expected one notification, got %+v and %v", result, err)
		}
		notification := result.Recorded[0]
		if notification.Key != "auth_error:2026-11-28" || notification.SpecHash != postRunTestSpecHash || notification.Event != monitormodels.NotificationEventAuthError {
			t.Errorf("unexpected notification %+v", notification)
		}
		if notification.Message != "the auth monitor tripped on 2026-11-28; re-authenticate the connector" {
			t.Errorf("unexpected message %q", notification.Message)
		}
	})

	t.Run("run-keyed line wins and is the only one", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventAuthError))

		result, err := postRunNotify(harness, postRunFailedOutcome("run-a-01", "unauthorized"), postRunReport(monitormodels.MonitorStatusTripped))

		if err != nil || len(result.Recorded) != 1 || result.Recorded[0].Key != "auth_error:run-a-01" {
			t.Errorf("expected only the run-keyed line, got %+v and %v", result, err)
		}
	})

	t.Run("no line when the auth check is not tripped or there is no report", func(t *testing.T) {
		for _, report := range []*monitormodels.MonitorReport{postRunReport(monitormodels.MonitorStatusOK), postRunReport(monitormodels.MonitorStatusWarn), postRunReport(monitormodels.MonitorStatusUnknown), nil} {
			harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventAuthError))

			result, err := postRunNotify(harness, postRunFailedOutcome("run-a-01", "runtime_exit_1"), report)

			if err != nil || len(result.Recorded) != 0 {
				t.Errorf("expected no notification, got %+v and %v", result, err)
			}
		}
	})
}

// T15 (R10, E13-E17; finder E-A30..E-A35): one line per failure streak, from the run index only.
func TestNotifyAfterRunRecordsOneLinePerFailureStreak(t *testing.T) {
	failed := func(index int) deploymodels.RunIndexEntry {
		return postRunIndexEntry(postRunRunID(index), deploymodels.RunStatusFailed, postRunStart(index), "runtime_exit_1")
	}
	succeeded := func(index int) deploymodels.RunIndexEntry {
		return postRunIndexEntry(postRunRunID(index), deploymodels.RunStatusSucceeded, postRunStart(index), "")
	}
	skipped := func(index int) deploymodels.RunIndexEntry {
		return postRunIndexEntry(postRunRunID(index), deploymodels.RunStatusSkipped, postRunStart(index), "")
	}
	refused := func(index int) deploymodels.RunIndexEntry {
		return postRunIndexEntry(postRunRunID(index), deploymodels.RunStatusRefused, postRunStart(index), "")
	}
	running := func(index int) deploymodels.RunIndexEntry {
		return postRunIndexEntry(postRunRunID(index), deploymodels.RunStatusRunning, postRunStart(index), "")
	}
	tiedStart := postRunStart(5)
	tied := func(index int) deploymodels.RunIndexEntry {
		return postRunIndexEntry(postRunRunID(index), deploymodels.RunStatusFailed, tiedStart, "runtime_exit_1")
	}

	testCases := []struct {
		name        string
		entries     []deploymodels.RunIndexEntry
		latestRun   int
		expectedKey string // "" means no notification
	}{
		{"E16 two failures", []deploymodels.RunIndexEntry{failed(1), failed(2)}, 2, ""},
		{"three failures", []deploymodels.RunIndexEntry{failed(1), failed(2), failed(3)}, 3, postRunRunID(1)},
		{"E14 success in the middle restarts the streak", []deploymodels.RunIndexEntry{failed(1), failed(2), succeeded(3), failed(4), failed(5), failed(6)}, 6, postRunRunID(4)},
		{"E14 streak not complete after the success", []deploymodels.RunIndexEntry{failed(1), failed(2), succeeded(3), failed(4), failed(5)}, 5, ""},
		{"newest succeeded", []deploymodels.RunIndexEntry{failed(1), failed(2), failed(3), succeeded(4)}, 4, ""},
		{"E15 skipped and refused are ignored", []deploymodels.RunIndexEntry{failed(1), skipped(2), failed(3), refused(4), failed(5)}, 5, postRunRunID(1)},
		{"E17 two lines of one run count once", []deploymodels.RunIndexEntry{failed(1), running(2), failed(2), failed(3)}, 3, postRunRunID(1)},
		{"E17 the last line of a run decides", []deploymodels.RunIndexEntry{failed(1), failed(2), failed(3), running(3)}, 3, ""},
		{"a longer streak keys on its first run", []deploymodels.RunIndexEntry{succeeded(1), failed(2), failed(3), failed(4), failed(5)}, 5, postRunRunID(2)},
		{"index lines out of start order", []deploymodels.RunIndexEntry{failed(3), failed(1), failed(2)}, 3, postRunRunID(1)},
		{"equal start times keep file order", []deploymodels.RunIndexEntry{tied(1), tied(2), tied(3)}, 3, postRunRunID(1)},
		{"empty index", []deploymodels.RunIndexEntry{}, 1, ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventConsecutiveFailures))
			postRunAppendIndex(t, harness, testCase.entries...)

			result, err := postRunNotify(harness, postRunFailedOutcome(postRunRunID(testCase.latestRun), "runtime_exit_1"), nil)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if testCase.expectedKey == "" {
				if len(result.Recorded) != 0 {
					t.Errorf("expected no notification, got %+v", result.Recorded)
				}
				return
			}
			if len(result.Recorded) != 1 || result.Recorded[0].Key != "3_consecutive_failures:"+testCase.expectedKey {
				t.Fatalf("expected one line keyed by %s, got %+v", testCase.expectedKey, result.Recorded)
			}
			if result.Recorded[0].Event != monitormodels.NotificationEventConsecutiveFailures || result.Recorded[0].Delivery != monitormodels.NotificationDeliveryLocalFile {
				t.Errorf("unexpected notification %+v", result.Recorded[0])
			}
		})
	}

	t.Run("the notification names the newest failed run, not the outcome's run", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventConsecutiveFailures))
		postRunAppendIndex(t, harness, succeeded(1), failed(2), failed(3), failed(4))

		result, err := postRunNotify(harness, postRunFailedOutcome(postRunRunID(1), "runtime_exit_1"), nil)

		if err != nil || len(result.Recorded) != 1 {
			t.Fatalf("expected one line, got %+v and %v", result, err)
		}
		if result.Recorded[0].RunID != postRunRunID(4) || !strings.HasSuffix(result.Recorded[0].Message, "latest "+postRunRunID(4)) {
			t.Errorf("expected the newest failed run %s, got %+v", postRunRunID(4), result.Recorded[0])
		}
	})

	t.Run("a missing index is no notification and no error", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventConsecutiveFailures))

		result, err := postRunNotify(harness, postRunFailedOutcome("run-a-01", "runtime_exit_1"), nil)

		if err != nil || len(result.Recorded) != 0 {
			t.Errorf("expected nothing, got %+v and %v", result, err)
		}
	})

	t.Run("E13 a fourth failure adds no line", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventConsecutiveFailures))
		postRunAppendIndex(t, harness, failed(1), failed(2), failed(3))
		_, _ = postRunNotify(harness, postRunFailedOutcome(postRunRunID(3), "runtime_exit_1"), nil)
		postRunAppendIndex(t, harness, failed(4))

		result, err := postRunNotify(harness, postRunFailedOutcome(postRunRunID(4), "runtime_exit_1"), nil)

		notifications := postRunListNotifications(t, harness)
		if err != nil || len(result.Recorded) != 0 || len(notifications) != 1 || notifications[0].Key != "3_consecutive_failures:"+postRunRunID(1) {
			t.Errorf("expected the one line keyed by run 1, got %+v (%v)", notifications, err)
		}
	})

	t.Run("message fills streak length, first and latest run", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventConsecutiveFailures))
		postRunAppendIndex(t, harness, failed(1), failed(2), failed(3))

		result, _ := postRunNotify(harness, postRunFailedOutcome(postRunRunID(3), "runtime_exit_1"), nil)

		expected := "3 production runs in a row failed since " + postRunRunID(1) + "; latest " + postRunRunID(3)
		if len(result.Recorded) != 1 || result.Recorded[0].Message != expected || result.Recorded[0].RunID != postRunRunID(3) {
			t.Errorf("expected message %q, got %+v", expected, result.Recorded)
		}
	})

	t.Run("R11 the streak line carries the report's spec hash", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventConsecutiveFailures))
		postRunAppendIndex(t, harness, failed(1), failed(2), failed(3))

		result, err := postRunNotify(harness, postRunFailedOutcome(postRunRunID(3), "runtime_exit_1"), postRunReport(monitormodels.MonitorStatusOK))

		if err != nil || len(result.Recorded) != 1 {
			t.Fatalf("expected one line, got %+v and %v", result, err)
		}
		if result.Recorded[0].SpecHash != postRunTestSpecHash {
			t.Errorf("expected spec hash %q, got %q", postRunTestSpecHash, result.Recorded[0].SpecHash)
		}
	})

	t.Run("R11 the streak line has no spec hash without a report", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventConsecutiveFailures))
		postRunAppendIndex(t, harness, failed(1), failed(2), failed(3))

		result, err := postRunNotify(harness, postRunFailedOutcome(postRunRunID(3), "runtime_exit_1"), nil)

		if err != nil || len(result.Recorded) != 1 {
			t.Fatalf("expected one line, got %+v and %v", result, err)
		}
		if result.Recorded[0].SpecHash != "" {
			t.Errorf("expected no spec hash, got %q", result.Recorded[0].SpecHash)
		}
	})
}

// T16 (R11, E20; finder E-A38, E-A40): an unsafe run id becomes `unknown` in the message but stays in the key; a
// reason with a secret never reaches the file or the logs.
func TestNotifyAfterRunKeepsUnsafeTextOutOfMessages(t *testing.T) {
	longRunID := "run-" + strings.Repeat("x", 86)

	t.Run("unsafe run id in an auth message", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventAuthError))

		result, err := postRunNotify(harness, postRunFailedOutcome(longRunID, "unauthorized"), nil)

		if err != nil || len(result.Recorded) != 1 {
			t.Fatalf("expected one notification, got %+v and %v", result, err)
		}
		if result.Recorded[0].Key != "auth_error:"+longRunID {
			t.Errorf("expected the key to keep the raw run id, got %q", result.Recorded[0].Key)
		}
		if result.Recorded[0].Message != "credentials stopped working in unknown (unauthorized); re-authenticate the connector" {
			t.Errorf("expected unknown in the message, got %q", result.Recorded[0].Message)
		}
	})

	t.Run("unsafe run ids in a streak message", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventConsecutiveFailures))
		firstRunID := "bad run id!"
		postRunAppendIndex(t, harness,
			postRunIndexEntry(firstRunID, deploymodels.RunStatusFailed, postRunStart(1), "x"),
			postRunIndexEntry("run-b-02", deploymodels.RunStatusFailed, postRunStart(2), "x"),
			postRunIndexEntry(longRunID, deploymodels.RunStatusFailed, postRunStart(3), "x"),
		)

		result, _ := postRunNotify(harness, postRunFailedOutcome(longRunID, "x"), nil)

		if len(result.Recorded) != 1 || result.Recorded[0].Key != "3_consecutive_failures:"+firstRunID {
			t.Fatalf("expected the key to keep the raw first run id, got %+v", result.Recorded)
		}
		if result.Recorded[0].Message != "3 production runs in a row failed since unknown; latest unknown" {
			t.Errorf("unexpected message %q", result.Recorded[0].Message)
		}
	})

	t.Run("a secret in the reason reaches neither the file nor the logs", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventAuthError))
		outcome := postRunFailedOutcome("run-a-01", "unauthorized")
		outcome.Reason = "the key " + postRunTestSecretValue + " was refused"

		_, err := postRunNotify(harness, outcome, nil)

		fileText, _ := harness.memoryStore.ReadFile(postRunNotificationsFile)
		if err != nil || strings.Contains(string(fileText), postRunTestSecretValue) || strings.Contains(harness.logBuffer.String(), postRunTestSecretValue) {
			t.Errorf("expected the secret nowhere, got file %q, logs %q, error %v", fileText, harness.logBuffer.String(), err)
		}
		if strings.Contains(string(fileText), "was refused") {
			t.Errorf("expected no reason text in the file, got %q", fileText)
		}
	})
}

// T17 (R12, E12): handling the same outcome twice appends nothing the second time; one Info line per new notice.
func TestNotifyAfterRunWritesEachKeyOnce(t *testing.T) {
	harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventAuthError))
	outcome := postRunFailedOutcome("run-a-01", "unauthorized")

	firstResult, firstError := postRunNotify(harness, outcome, nil)
	secondResult, secondError := postRunNotify(harness, outcome, nil)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	if len(firstResult.Recorded) != 1 || len(secondResult.Recorded) != 0 {
		t.Errorf("expected 1 then 0 recorded, got %d and %d", len(firstResult.Recorded), len(secondResult.Recorded))
	}
	if len(postRunListNotifications(t, harness)) != 1 {
		t.Errorf("expected one line in the file")
	}
	infoLines := postRunLogLinesWith(harness.logBuffer, "level=INFO", "failure notification recorded")
	if len(infoLines) != 1 {
		t.Fatalf("expected one Info line, got:\n%s", harness.logBuffer.String())
	}
	for _, expectedText := range []string{"auth_error", "run-a-01", "email"} {
		if !strings.Contains(infoLines[0], expectedText) {
			t.Errorf("expected %q in the Info line %q", expectedText, infoLines[0])
		}
	}
}

// T18 (R13, E21, E22): a corrupt or unreadable log writes nothing; a failing second append keeps the first line and
// is ErrSavingNotification; a run index read failure is ErrLoadingFailureNotificationInput.
func TestNotifyAfterRunReturnsStorageErrors(t *testing.T) {
	bothEvents := postRunPolicy(monitormodels.NotificationEventAuthError, monitormodels.NotificationEventConsecutiveFailures)

	t.Run("corrupt log, nothing appended", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, bothEvents)
		corruptContent := "{\"schema_version\":1,\"key\":\"auth_error:run-x\",\"event\":\"auth_error\"}\nnot json\n"
		if err := harness.memoryStore.WriteFile(postRunNotificationsFile, []byte(corruptContent)); err != nil {
			t.Fatalf("arrange: %v", err)
		}

		_, err := postRunNotify(harness, postRunFailedOutcome("run-a-01", "unauthorized"), nil)

		var corruptError *monitorerrors.ErrNotificationLogCorrupt
		if !errors.As(err, &corruptError) || corruptError.Line != 2 {
			t.Fatalf("expected ErrNotificationLogCorrupt for line 2, got %v", err)
		}
		fileText, _ := harness.memoryStore.ReadFile(postRunNotificationsFile)
		if string(fileText) != corruptContent {
			t.Errorf("expected the file untouched, got %q", fileText)
		}
	})

	t.Run("unreadable log", func(t *testing.T) {
		harness := postRunNewHarness(t, postRunFailingStore(func(store *postRunPathFailingFileStore) {
			store.failReadPath = postRunNotificationsFile
		}), bothEvents)

		_, err := postRunNotify(harness, postRunFailedOutcome("run-a-01", "unauthorized"), nil)

		var loadError *monitorerrors.ErrLoadingFailureNotificationInput
		if !errors.As(err, &loadError) || loadError.Artifact != "notifications.jsonl" {
			t.Errorf("expected ErrLoadingFailureNotificationInput naming notifications.jsonl, got %v", err)
		}
	})

	t.Run("run index read fails", func(t *testing.T) {
		harness := postRunNewHarness(t, postRunFailingStore(func(store *postRunPathFailingFileStore) {
			store.failReadPath = postRunRunIndexFile
		}), postRunPolicy(monitormodels.NotificationEventConsecutiveFailures))

		_, err := postRunNotify(harness, postRunFailedOutcome("run-a-01", "runtime_exit_1"), nil)

		var loadError *monitorerrors.ErrLoadingFailureNotificationInput
		if !errors.As(err, &loadError) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected ErrLoadingFailureNotificationInput wrapping the disk error, got %v", err)
		}
	})

	t.Run("second append fails, the first line stays", func(t *testing.T) {
		harness := postRunNewHarness(t, postRunFailingStore(func(store *postRunPathFailingFileStore) {
			store.failAppendPath = postRunNotificationsFile
			store.failAppendFromCall = 2
		}), bothEvents)
		postRunAppendIndex(t, harness,
			postRunIndexEntry("run-a-01", deploymodels.RunStatusFailed, postRunStart(1), "x"),
			postRunIndexEntry("run-b-02", deploymodels.RunStatusFailed, postRunStart(2), "x"),
			postRunIndexEntry("run-c-03", deploymodels.RunStatusFailed, postRunStart(3), "unauthorized"),
		)

		_, err := postRunNotify(harness, postRunFailedOutcome("run-c-03", "unauthorized"), nil)

		var savingError *monitorerrors.ErrSavingNotification
		if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Fatalf("expected ErrSavingNotification wrapping the disk error, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || savingError.ErrorCode() != "notification_save_failed" {
			t.Errorf("expected exit 1 and its code, got %d and %q", sharederrors.ExitCodeFor(err), savingError.ErrorCode())
		}
		notifications := postRunListNotifications(t, harness)
		if len(notifications) != 1 || notifications[0].Event != monitormodels.NotificationEventAuthError {
			t.Errorf("expected the first (auth_error) line to stay, got %+v", notifications)
		}
	})
}

// T19 (R15, R16): only notifications.jsonl is added; the dependencies hold repositories, a clock and a logger and
// nothing that reaches outside the process.
func TestFailureNotificationServiceWritesOnlyTheNotificationsFile(t *testing.T) {
	harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventAuthError, monitormodels.NotificationEventConsecutiveFailures))
	postRunAppendIndex(t, harness, postRunIndexEntry("run-a-01", deploymodels.RunStatusFailed, postRunStart(1), "unauthorized"))
	filesBefore, _ := harness.memoryStore.ListFiles("")

	_, err := postRunNotify(harness, postRunFailedOutcome("run-a-01", "unauthorized"), nil)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	filesAfter, _ := harness.memoryStore.ListFiles("")
	newFiles := []string{}
	for _, file := range filesAfter {
		known := false
		for _, before := range filesBefore {
			if before == file {
				known = true
			}
		}
		if !known {
			newFiles = append(newFiles, file)
		}
	}
	if !reflect.DeepEqual(newFiles, []string{postRunNotificationsFile}) {
		t.Errorf("expected only notifications.jsonl to be added, got %v", newFiles)
	}
	for _, untouchedFile := range []string{postRunSeenFile, "deploy/deployment.json", "alerts.jsonl"} {
		if exists, _ := harness.memoryStore.FileExists(untouchedFile); exists {
			t.Errorf("expected %s not to exist", untouchedFile)
		}
	}

	dependenciesType := reflect.TypeOf(monitor.FailureNotificationDependencies{})
	expectedFields := []string{"IntentRepository", "RunRepository", "NotificationRepository", "Clock", "Logger"}
	actualFields := []string{}
	for index := 0; index < dependenciesType.NumField(); index++ {
		actualFields = append(actualFields, dependenciesType.Field(index).Name)
	}
	if !reflect.DeepEqual(actualFields, expectedFields) {
		t.Errorf("expected the dependencies %v only, got %v", expectedFields, actualFields)
	}
}

// T36 (R08; finder E-A18, E-A19, E-A21, E-A24): an empty or missing `on` writes nothing; padded, mixed-case and
// blank names are unsupported; an unsupported name does not stop the supported ones after it; a blank channel
// is stored as it is.
func TestNotifyAfterRunHandlesOddPolicyShapes(t *testing.T) {
	authOutcome := postRunFailedOutcome("run-a-01", "unauthorized")

	for name, events := range map[string][]string{"nil on": nil, "empty on": {}} {
		t.Run(name, func(t *testing.T) {
			harness := postRunNewHarness(t, nil, postRunPolicy(events...))

			result, err := postRunNotify(harness, authOutcome, postRunReport(monitormodels.MonitorStatusTripped))

			if err != nil || len(result.Recorded) != 0 {
				t.Errorf("expected nothing recorded, got %+v and %v", result, err)
			}
			if exists, _ := harness.memoryStore.FileExists(postRunNotificationsFile); exists {
				t.Errorf("expected no notifications.jsonl")
			}
		})
	}

	for _, eventName := range []string{" auth_error", "auth_error ", "Auth_Error", "AUTH_ERROR", ""} {
		t.Run("unsupported name "+eventName, func(t *testing.T) {
			harness := postRunNewHarness(t, nil, postRunPolicy(eventName))

			result, err := postRunNotify(harness, authOutcome, nil)

			if err != nil || len(result.Recorded) != 0 {
				t.Errorf("expected nothing recorded, got %+v and %v", result, err)
			}
			if len(postRunLogLinesWith(harness.logBuffer, "unsupported failure policy event")) != 1 {
				t.Errorf("expected one unsupported-event Info line, got:\n%s", harness.logBuffer.String())
			}
		})
	}

	t.Run("an unsupported name first does not stop the loop", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, postRunPolicy("slack_ping", monitormodels.NotificationEventAuthError))

		result, err := postRunNotify(harness, authOutcome, nil)

		if err != nil || len(result.Recorded) != 1 || result.Recorded[0].Key != "auth_error:run-a-01" {
			t.Errorf("expected the auth_error line, got %+v and %v", result, err)
		}
		if len(postRunLogLinesWith(harness.logBuffer, "unsupported failure policy event", "slack_ping")) != 1 {
			t.Errorf("expected the Info line for slack_ping")
		}
	})

	t.Run("a blank channel is stored as it is", func(t *testing.T) {
		harness := postRunNewHarness(t, nil, &intakemodels.FailurePolicy{Notify: "", On: []string{monitormodels.NotificationEventAuthError}})

		result, err := postRunNotify(harness, authOutcome, nil)

		if err != nil || len(result.Recorded) != 1 || result.Recorded[0].Channel != "" {
			t.Errorf("expected one line with a blank channel, got %+v and %v", result, err)
		}
	})
}

// T37 (R09, R11; finder E-A29, E-A64): the date key and `at` use UTC, also when the clock is in another zone, and
// across the UTC day boundary.
func TestNotifyAfterRunUsesUTCForDateKeyAndTime(t *testing.T) {
	newYork := time.FixedZone("UTC-5", -5*60*60)
	testCases := []struct {
		name        string
		clockTime   time.Time
		expectedKey string
	}{
		{"local evening is the next UTC day", time.Date(2026, 11, 28, 23, 30, 0, 0, newYork), "auth_error:2026-11-29"},
		{"UTC 23:59:59", time.Date(2026, 11, 28, 23, 59, 59, 0, time.UTC), "auth_error:2026-11-28"},
		{"UTC 00:00:00", time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), "auth_error:2026-11-29"},
		{"local morning is the previous UTC day", time.Date(2026, 11, 29, 1, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60)), "auth_error:2026-11-28"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventAuthError))
			logger, _ := postRunLogger()
			service, err := monitor.NewFailureNotificationService(monitor.FailureNotificationDependencies{
				IntentRepository:       harness.intentRepository,
				RunRepository:          harness.runRepository,
				NotificationRepository: harness.notificationRepository,
				Clock:                  func() time.Time { return testCase.clockTime },
				Logger:                 logger,
			})
			if err != nil {
				t.Fatalf("arrange: %v", err)
			}

			result, notifyError := service.NotifyAfterRun(context.Background(), monitor.FailureNotificationRequest{
				Outcome: postRunFailedOutcome("run-a-01", "runtime_exit_1"),
				Report:  postRunReport(monitormodels.MonitorStatusTripped),
			})

			if notifyError != nil || len(result.Recorded) != 1 {
				t.Fatalf("expected one notification, got %+v and %v", result, notifyError)
			}
			if result.Recorded[0].Key != testCase.expectedKey {
				t.Errorf("expected key %s, got %s", testCase.expectedKey, result.Recorded[0].Key)
			}
			if !result.Recorded[0].At.Equal(testCase.clockTime) || result.Recorded[0].At.Location() != time.UTC {
				t.Errorf("expected at to be the clock time in UTC, got %v", result.Recorded[0].At)
			}
		})
	}
}
