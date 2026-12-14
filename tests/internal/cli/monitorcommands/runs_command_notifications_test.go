package monitorcommands_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	monitorcommands "harness_cli/internal/cli/monitorcommands"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/testutil"
)

// postRunCommandBlockTwoNotices is the §4.6 text block for the two example notifications.
const postRunCommandBlockTwoNotices = `Notifications (2 new):
  2026-12-09T03:05:00Z  3_consecutive_failures (email)  3 production runs in a row failed since run-20261209T010000-a1b2c3; latest run-20261209T030000-d4e5f6
  2026-12-09T03:05:00Z  auth_error (email)  credentials stopped working in run-20261209T030000-d4e5f6 (unauthorized); re-authenticate the connector
`

// postRunFakeQueryService is a FailureNotificationQueryService that returns a fixed answer and counts its calls.
type postRunFakeQueryService struct {
	notifications []monitormodels.Notification
	err           error
	calls         int
}

// TakeUnseenNotifications counts the call and returns the fixed answer.
func (service *postRunFakeQueryService) TakeUnseenNotifications(ctx context.Context) ([]monitormodels.Notification, error) {
	service.calls++
	return service.notifications, service.err
}

// postRunFakeRunQueryService is a RunQueryService that returns fixed runs or an error and counts its calls.
type postRunFakeRunQueryService struct {
	runs  []deploymodels.RunIndexEntry
	err   error
	calls int
}

// ListRuns counts the call and returns the fixed answer.
func (service *postRunFakeRunQueryService) ListRuns(limit int) ([]deploymodels.RunIndexEntry, error) {
	service.calls++
	return service.runs, service.err
}

// GetRunLog is not used by these tests.
func (service *postRunFakeRunQueryService) GetRunLog(runID string) (*deploymodels.RunLog, error) {
	return nil, errors.New("not used")
}

// postRunFakeCommandDeployService is a DeployService whose StartRun returns a fixed outcome.
type postRunFakeCommandDeployService struct {
	outcome    deploymodels.RunOutcome
	startCalls int
}

// Deploy is not used by these tests.
func (service *postRunFakeCommandDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	return nil, errors.New("not used")
}

// Undeploy is not used by these tests.
func (service *postRunFakeCommandDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	return nil, errors.New("not used")
}

// StartRun counts the call and returns the fixed outcome.
func (service *postRunFakeCommandDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	service.startCalls++
	return service.outcome, nil
}

// DecideRun is not used by these tests.
func (service *postRunFakeCommandDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	return deploymodels.RunOutcome{}, errors.New("not used")
}

// postRunCommandNotifications are the two §4.1 example notifications.
func postRunCommandNotifications() []monitormodels.Notification {
	noticeTime := time.Date(2026, 12, 9, 3, 5, 0, 0, time.UTC)
	return []monitormodels.Notification{
		{SchemaVersion: 1, Key: "3_consecutive_failures:run-20261209T010000-a1b2c3", Event: monitormodels.NotificationEventConsecutiveFailures, Channel: "email",
			Delivery: monitormodels.NotificationDeliveryLocalFile, RunID: "run-20261209T030000-d4e5f6", At: noticeTime,
			Message: "3 production runs in a row failed since run-20261209T010000-a1b2c3; latest run-20261209T030000-d4e5f6"},
		{SchemaVersion: 1, Key: "auth_error:run-20261209T030000-d4e5f6", Event: monitormodels.NotificationEventAuthError, Channel: "email",
			Delivery: monitormodels.NotificationDeliveryLocalFile, RunID: "run-20261209T030000-d4e5f6", At: noticeTime,
			Message: "credentials stopped working in run-20261209T030000-d4e5f6 (unauthorized); re-authenticate the connector"},
	}
}

// postRunCommandRuns are two run index entries.
func postRunCommandRuns() []deploymodels.RunIndexEntry {
	return []deploymodels.RunIndexEntry{
		{SchemaVersion: 1, RunID: "run-20261209T030000-d4e5f6", Status: deploymodels.RunStatusFailed, Trigger: deploymodels.RunTriggerSchedule,
			ErrorCode: "unauthorized", StartedAt: time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)},
		{SchemaVersion: 1, RunID: "run-20261209T010000-a1b2c3", Status: deploymodels.RunStatusSucceeded, Trigger: deploymodels.RunTriggerSchedule,
			StartedAt: time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC)},
	}
}

// postRunDecodeOneJSONObject decodes the text as exactly one JSON object and fails the test otherwise.
func postRunDecodeOneJSONObject(t *testing.T, text string) map[string]json.RawMessage {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(text))
	object := map[string]json.RawMessage{}
	if err := decoder.Decode(&object); err != nil {
		t.Fatalf("expected one JSON object, got %q (%v)", text, err)
	}
	if decoder.More() {
		t.Fatalf("expected only one JSON object, got %q", text)
	}
	return object
}

// T24 (R23, R26, E29, E30, E37, E39; finder E-A58..E-A62): the block comes after the runs or after `No runs yet.`;
// --json gets a `notifications` field in the same object; no unseen notices means S51's output byte for byte; the old
// constructor and a nil service make no notification call; `runs start` is unchanged.
func TestRunsCommandPrintsUnseenNotificationsAfterTheRuns(t *testing.T) {
	baselineText := clitest.RunCommand(t, monitorcommands.NewRunsCommand(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}), "")
	baselineJSON := clitest.RunCommand(t, monitorcommands.NewRunsCommand(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}), "", "--json")
	baselineEmpty := clitest.RunCommand(t, monitorcommands.NewRunsCommand(&postRunFakeRunQueryService{runs: []deploymodels.RunIndexEntry{}}, &postRunFakeCommandDeployService{}), "")

	t.Run("block after the run rows", func(t *testing.T) {
		queryService := &postRunFakeQueryService{notifications: postRunCommandNotifications()}
		runQueryService := &postRunFakeRunQueryService{runs: postRunCommandRuns()}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(runQueryService, &postRunFakeCommandDeployService{}, queryService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
			t.Fatalf("expected success and no stderr, got %d and %q", result.ExitCode, result.Stderr)
		}
		if result.Stdout != baselineText.Stdout+postRunCommandBlockTwoNotices {
			t.Errorf("expected S51's rows then the block, got:\n%s", result.Stdout)
		}
		if queryService.calls != 1 || runQueryService.calls != 1 {
			t.Errorf("expected one call each, got %d and %d", queryService.calls, runQueryService.calls)
		}
	})

	t.Run("block after No runs yet.", func(t *testing.T) {
		queryService := &postRunFakeQueryService{notifications: postRunCommandNotifications()}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(&postRunFakeRunQueryService{runs: []deploymodels.RunIndexEntry{}}, &postRunFakeCommandDeployService{}, queryService), "")

		if result.Stdout != "No runs yet.\n"+postRunCommandBlockTwoNotices || baselineEmpty.Stdout != "No runs yet.\n" {
			t.Errorf("expected `No runs yet.` then the block, got:\n%s", result.Stdout)
		}
	})

	t.Run("json carries a notifications field in one object", func(t *testing.T) {
		queryService := &postRunFakeQueryService{notifications: postRunCommandNotifications()}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}, queryService), "", "--json")

		object := postRunDecodeOneJSONObject(t, result.Stdout)
		if _, found := object["runs"]; !found {
			t.Errorf("expected the runs field, got %s", result.Stdout)
		}
		var notificationObjects []map[string]any
		if err := json.Unmarshal(object["notifications"], &notificationObjects); err != nil || len(notificationObjects) != 2 {
			t.Fatalf("expected 2 notifications in the JSON, got %s (%v)", object["notifications"], err)
		}
		first := notificationObjects[1]
		if first["key"] != "auth_error:run-20261209T030000-d4e5f6" || first["delivery"] != "local_file" || first["at"] != "2026-12-09T03:05:00Z" || first["channel"] != "email" {
			t.Errorf("unexpected notification object %v", first)
		}
	})

	t.Run("none unseen is S51's output byte for byte", func(t *testing.T) {
		queryService := &postRunFakeQueryService{}

		textResult := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}, queryService), "")
		jsonResult := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}, queryService), "", "--json")

		if textResult.Stdout != baselineText.Stdout || jsonResult.Stdout != baselineJSON.Stdout {
			t.Errorf("expected the S51 output, got %q and %q", textResult.Stdout, jsonResult.Stdout)
		}
		if _, found := postRunDecodeOneJSONObject(t, jsonResult.Stdout)["notifications"]; found {
			t.Errorf("expected no notifications key")
		}
		if queryService.calls != 2 {
			t.Errorf("expected the notification service called once per command, got %d", queryService.calls)
		}
	})

	t.Run("a nil service makes no call and no panic", func(t *testing.T) {
		result := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}, nil), "")

		if result.Stdout != baselineText.Stdout || result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Errorf("expected the S51 output, got %q", result.Stdout)
		}
	})

	t.Run("exactly 20 returned says more to come", func(t *testing.T) {
		twentyNotifications := []monitormodels.Notification{}
		for len(twentyNotifications) < 20 {
			twentyNotifications = append(twentyNotifications, postRunCommandNotifications()[1])
		}
		queryService := &postRunFakeQueryService{notifications: twentyNotifications}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}, queryService), "")

		if !strings.Contains(result.Stdout, "Notifications (20 new, more to come):\n") {
			t.Errorf("expected the 20-new header, got:\n%s", result.Stdout)
		}
		if strings.Count(result.Stdout, "auth_error (email)") != 20 {
			t.Errorf("expected 20 lines in the block")
		}
	})

	t.Run("runs start is unchanged and asks for no notices", func(t *testing.T) {
		queryService := &postRunFakeQueryService{notifications: postRunCommandNotifications()}
		deployService := &postRunFakeCommandDeployService{outcome: deploymodels.RunOutcome{RunID: "run-a-01", Status: deploymodels.RunStatusSucceeded}}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(&postRunFakeRunQueryService{}, deployService, queryService), "", "start")

		if result.Stdout != "Run run-a-01 succeeded\n" || queryService.calls != 0 || deployService.startCalls != 1 {
			t.Errorf("expected S51's line and no notification call, got %q and %d calls", result.Stdout, queryService.calls)
		}
	})
}

// T25 (R23, R25, E33, E34): a notification error is a `warning:` line on stderr and never changes the exit code;
// notices that came back are still printed; a failed list makes no notification call.
func TestRunsCommandKeepsExitCodeWhenNotificationsFail(t *testing.T) {
	t.Run("E33 the marker could not be saved", func(t *testing.T) {
		savingError := monitorerrors.NewErrSavingNotificationSeen(testutil.ErrDiskFull)
		queryService := &postRunFakeQueryService{notifications: postRunCommandNotifications(), err: savingError}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}, queryService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Errorf("expected exit 0, got %d", result.ExitCode)
		}
		if result.Stderr != "warning: "+savingError.Error()+"\n" {
			t.Errorf("expected the warning line only, got %q", result.Stderr)
		}
		if !strings.HasSuffix(result.Stdout, postRunCommandBlockTwoNotices) {
			t.Errorf("expected the notices printed anyway, got:\n%s", result.Stdout)
		}
	})

	t.Run("E34 the log is corrupt", func(t *testing.T) {
		corruptError := monitorerrors.NewErrNotificationLogCorrupt(2, "not JSON")
		queryService := &postRunFakeQueryService{err: corruptError}
		baseline := clitest.RunCommand(t, monitorcommands.NewRunsCommand(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}), "")

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}, queryService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != baseline.Stdout {
			t.Errorf("expected exit 0 and no block, got %d and %q", result.ExitCode, result.Stdout)
		}
		if result.Stderr != "warning: notifications.jsonl line 2 is corrupt: not JSON\n" {
			t.Errorf("expected the warning line, got %q", result.Stderr)
		}
	})

	t.Run("json stays one object when the warning is printed", func(t *testing.T) {
		queryService := &postRunFakeQueryService{notifications: postRunCommandNotifications(), err: monitorerrors.NewErrSavingNotificationSeen(testutil.ErrDiskFull)}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(&postRunFakeRunQueryService{runs: postRunCommandRuns()}, &postRunFakeCommandDeployService{}, queryService), "", "--json")

		object := postRunDecodeOneJSONObject(t, result.Stdout)
		if _, found := object["notifications"]; !found || result.ExitCode != sharederrors.ExitCodeSuccess || !strings.HasPrefix(result.Stderr, "warning: ") {
			t.Errorf("expected notifications in the object, exit 0 and a warning, got %d and %q", result.ExitCode, result.Stderr)
		}
	})

	t.Run("a failed list makes no notification call", func(t *testing.T) {
		queryService := &postRunFakeQueryService{notifications: postRunCommandNotifications()}
		listError := sharederrors.NewErrInvalidInput("limit", "must be 1 to 1000")
		runQueryService := &postRunFakeRunQueryService{err: listError}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommandWithNotifications(runQueryService, &postRunFakeCommandDeployService{}, queryService), "")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || queryService.calls != 0 || result.Stdout != "" {
			t.Errorf("expected exit 2, no notification call and no output, got %d, %d calls, %q", result.ExitCode, queryService.calls, result.Stdout)
		}
	})
}
