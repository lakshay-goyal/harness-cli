package monitorcommands_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	monitorcommands "harness_cli/internal/cli/monitorcommands"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/testutil"
)

// postRunFakeMonitorCommandService is a MonitorService that returns a fixed report and error and counts its calls.
type postRunFakeMonitorCommandService struct {
	report monitormodels.MonitorReport
	err    error
	calls  int
}

// CheckMonitors counts the call and returns the fixed answer.
func (service *postRunFakeMonitorCommandService) CheckMonitors(ctx context.Context) (monitormodels.MonitorReport, error) {
	service.calls++
	return service.report, service.err
}

// postRunOneNotice is the auth_error example notification.
func postRunOneNotice() []monitormodels.Notification {
	return postRunCommandNotifications()[1:]
}

// postRunTrippedMonitorService is a service that returns the §4.6 report with the exit-6 error.
func postRunTrippedMonitorService() *postRunFakeMonitorCommandService {
	return &postRunFakeMonitorCommandService{report: monitorCommandReport(), err: monitorerrors.NewErrMonitorTripped([]string{monitormodels.MonitorCheckAuth})}
}

// T26 (R24, R26, E36; finder E-A56, E-A57): the report, then the block, then the monitor's own exit code; --json gets
// a `notifications` field after `tripped` in one object; no unseen notices means S55's output; a nil service makes
// no call.
func TestMonitorCommandPrintsUnseenNotificationsAfterTheReport(t *testing.T) {
	baselineText := clitest.RunCommand(t, monitorcommands.NewMonitorCommand(postRunTrippedMonitorService()), "")
	baselineJSON := clitest.RunCommand(t, monitorcommands.NewMonitorCommand(postRunTrippedMonitorService()), "", "--json")

	t.Run("E36 report, block, exit 6", func(t *testing.T) {
		queryService := &postRunFakeQueryService{notifications: postRunOneNotice()}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommandWithNotifications(postRunTrippedMonitorService(), queryService), "")

		expectedBlock := "Notifications (1 new):\n  2026-12-09T03:05:00Z  auth_error (email)  credentials stopped working in run-20261209T030000-d4e5f6 (unauthorized); re-authenticate the connector\n"
		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
		if result.Stdout != baselineText.Stdout+expectedBlock || baselineText.Stdout != monitorCommandExpectedText {
			t.Errorf("expected S55's report then the block, got:\n%s", result.Stdout)
		}
		if queryService.calls != 1 {
			t.Errorf("expected one notification call, got %d", queryService.calls)
		}
	})

	t.Run("json has one object with notifications after tripped", func(t *testing.T) {
		queryService := &postRunFakeQueryService{notifications: postRunOneNotice()}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommandWithNotifications(postRunTrippedMonitorService(), queryService), "", "--json")

		object := postRunDecodeOneJSONObject(t, result.Stdout)
		if _, found := object["notifications"]; !found || result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Fatalf("expected a notifications field and exit 6, got %d and %s", result.ExitCode, result.Stdout)
		}
		if strings.Index(result.Stdout, `"tripped"`) > strings.Index(result.Stdout, `"notifications"`) {
			t.Errorf("expected notifications after tripped, got:\n%s", result.Stdout)
		}
	})

	t.Run("none unseen is S55's output", func(t *testing.T) {
		queryService := &postRunFakeQueryService{}

		textResult := clitest.RunCommand(t, monitorcommands.NewMonitorCommandWithNotifications(postRunTrippedMonitorService(), queryService), "")
		jsonResult := clitest.RunCommand(t, monitorcommands.NewMonitorCommandWithNotifications(postRunTrippedMonitorService(), queryService), "", "--json")

		if textResult.Stdout != baselineText.Stdout || jsonResult.Stdout != baselineJSON.Stdout {
			t.Errorf("expected S55's output")
		}
		if _, found := postRunDecodeOneJSONObject(t, jsonResult.Stdout)["notifications"]; found {
			t.Errorf("expected no notifications key")
		}
	})

	t.Run("a nil service makes no call", func(t *testing.T) {
		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommandWithNotifications(postRunTrippedMonitorService(), nil), "")

		if result.Stdout != baselineText.Stdout || result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected S55's output and exit 6, got %d and %q", result.ExitCode, result.Stdout)
		}
	})

	t.Run("a healthy monitor prints the block and exits 0", func(t *testing.T) {
		monitorService := &postRunFakeMonitorCommandService{report: monitorCommandReport()}
		queryService := &postRunFakeQueryService{notifications: postRunOneNotice()}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommandWithNotifications(monitorService, queryService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || !strings.HasSuffix(result.Stdout, "re-authenticate the connector\n") {
			t.Errorf("expected exit 0 and the block, got %d and %q", result.ExitCode, result.Stdout)
		}
	})
}

// T27 (R24, R25, E35; finder E-A55, E-A57): with no report there is no notification call and nothing extra; a
// notification error is a warning and the monitor's exit code stays; a report with another error keeps that error.
func TestMonitorCommandSkipsNotificationsWhenNoReportCameBack(t *testing.T) {
	t.Run("E35 nothing deployed", func(t *testing.T) {
		monitorService := &postRunFakeMonitorCommandService{err: monitorerrors.NewErrNothingDeployed("")}
		queryService := &postRunFakeQueryService{notifications: postRunOneNotice()}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommandWithNotifications(monitorService, queryService), "")

		if result.ExitCode != sharederrors.ExitCodeNotFound || result.Stdout != "" || queryService.calls != 0 {
			t.Errorf("expected exit 3, no output and no notification call, got %d, %q, %d", result.ExitCode, result.Stdout, queryService.calls)
		}
		if strings.Contains(result.Stderr, "warning:") {
			t.Errorf("expected no warning, got %q", result.Stderr)
		}
	})

	t.Run("a notification error keeps exit 6", func(t *testing.T) {
		savingError := monitorerrors.NewErrSavingNotificationSeen(testutil.ErrDiskFull)
		queryService := &postRunFakeQueryService{notifications: postRunOneNotice(), err: savingError}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommandWithNotifications(postRunTrippedMonitorService(), queryService), "")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
		if !strings.Contains(result.Stderr, "warning: "+savingError.Error()+"\n") {
			t.Errorf("expected the warning line, got %q", result.Stderr)
		}
		if !strings.Contains(result.Stdout, "Notifications (1 new):") {
			t.Errorf("expected the notice printed anyway, got %q", result.Stdout)
		}
	})

	t.Run("a corrupt log is a warning and exit 0", func(t *testing.T) {
		monitorService := &postRunFakeMonitorCommandService{report: monitorCommandReport()}
		queryService := &postRunFakeQueryService{err: monitorerrors.NewErrNotificationLogCorrupt(2, "not JSON")}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommandWithNotifications(monitorService, queryService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != monitorCommandExpectedText {
			t.Errorf("expected exit 0 and S55's text, got %d and %q", result.ExitCode, result.Stdout)
		}
		if result.Stderr != "warning: notifications.jsonl line 2 is corrupt: not JSON\n" {
			t.Errorf("expected the warning line, got %q", result.Stderr)
		}
	})

	t.Run("a report with another error returns that error", func(t *testing.T) {
		otherError := errors.New("alert write failed")
		monitorService := &postRunFakeMonitorCommandService{report: monitorCommandReport(), err: otherError}
		queryService := &postRunFakeQueryService{notifications: postRunOneNotice()}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommandWithNotifications(monitorService, queryService), "", "--json")

		postRunDecodeOneJSONObject(t, result.Stdout)
		if result.ExitCode != sharederrors.ExitCodeInternalError || queryService.calls != 1 {
			t.Errorf("expected the monitor's own exit 1 and one notification call, got %d and %d", result.ExitCode, queryService.calls)
		}
	})
}
