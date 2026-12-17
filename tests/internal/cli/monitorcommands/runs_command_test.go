package monitorcommands_test

import (
	"reflect"
	"testing"
	"time"

	monitorcommands "harness_cli/internal/cli/monitorcommands"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/deploymodels"
)

// deployCommandRuns are two index rows: a succeeded canary run and a running one.
func deployCommandRuns() []deploymodels.RunIndexEntry {
	finishedAt := time.Date(2026, 11, 30, 12, 0, 9, 0, time.UTC)
	return []deploymodels.RunIndexEntry{
		{RunID: deployCommandRunID, Status: deploymodels.RunStatusSucceeded, Trigger: deploymodels.RunTriggerSchedule, Canary: true,
			StartedAt: time.Date(2026, 11, 30, 12, 0, 2, 0, time.UTC), FinishedAt: &finishedAt},
		{RunID: "run-20261130T110000-ffffff", Status: deploymodels.RunStatusFailed, Trigger: deploymodels.RunTriggerManual, Canary: true, ErrorCode: "runtime_exit_1",
			StartedAt: time.Date(2026, 11, 30, 11, 0, 0, 0, time.UTC)},
	}
}

// T45 (R17, R19, R32, R36, §4.8; finder E43, E45): forge runs prints one row per run (default limit 20, --limit
// passed on), --json prints {"runs": […]} only, no runs prints `No runs yet.`; `runs start --scheduled` prints
// `not a fire time` for an empty outcome, and a manual start prints the run line; a bad --limit or extra arguments
// fail before the service.
func TestRunsCommandListsRunsAndStartsOne(t *testing.T) {
	t.Run("list text", func(t *testing.T) {
		runQueryService := &deployCommandFakeRunQueryService{runs: deployCommandRuns()}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommand(runQueryService, &deployCommandFakeDeployService{}), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got %d (%q)", result.ExitCode, result.Stderr)
		}
		lines := deployCommandNormalisedLines(result.Stdout)
		if len(lines) != 2 || lines[0] != deployCommandRunID+" succeeded schedule canary 2026-11-30T12:00:02Z" {
			t.Errorf("expected the §4.8 rows, got %q", lines)
		}
		if !reflect.DeepEqual(runQueryService.limits, []int{20}) {
			t.Errorf("expected the default limit 20, got %v", runQueryService.limits)
		}
	})

	t.Run("limit", func(t *testing.T) {
		runQueryService := &deployCommandFakeRunQueryService{runs: deployCommandRuns()}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommand(runQueryService, &deployCommandFakeDeployService{}), "", "--limit", "5")

		if result.ExitCode != sharederrors.ExitCodeSuccess || !reflect.DeepEqual(runQueryService.limits, []int{5}) {
			t.Errorf("expected --limit 5 passed on, got %v (%d)", runQueryService.limits, result.ExitCode)
		}
	})

	t.Run("json", func(t *testing.T) {
		runQueryService := &deployCommandFakeRunQueryService{runs: deployCommandRuns()}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommand(runQueryService, &deployCommandFakeDeployService{}), "", "--json")

		object := deployCommandRequireOneJSONObject(t, result.Stdout)
		if _, found := object["runs"]; !found || result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Errorf("expected {\"runs\": …}, got %s", result.Stdout)
		}
	})

	t.Run("no runs", func(t *testing.T) {
		runQueryService := &deployCommandFakeRunQueryService{runs: []deploymodels.RunIndexEntry{}}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommand(runQueryService, &deployCommandFakeDeployService{}), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != "No runs yet.\n" {
			t.Errorf("expected `No runs yet.`, got %q", result.Stdout)
		}
	})

	t.Run("start scheduled, not a fire time", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{outcome: deploymodels.RunOutcome{}}

		result := clitest.RunCommand(t, monitorcommands.NewRunsCommand(&deployCommandFakeRunQueryService{}, deployService), "", "start", "--scheduled")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != "not a fire time\n" {
			t.Errorf("expected `not a fire time`, got %d and %q", result.ExitCode, result.Stdout)
		}
		if !reflect.DeepEqual(deployService.startScheduled, []bool{true}) {
			t.Errorf("expected StartRun(scheduled=true), got %v", deployService.startScheduled)
		}
	})

	startCases := []struct {
		name         string
		outcome      deploymodels.RunOutcome
		expectedLine string
	}{
		{name: "waiting canary run", outcome: deploymodels.RunOutcome{RunID: deployCommandRunID, Status: deploymodels.RunStatusWaitingApproval, Trigger: deploymodels.RunTriggerManual,
			Canary: true, DeploymentStatus: deploymodels.DeploymentStatusCanary, GoodCanaryRuns: 1, CanaryRunsRequired: 3},
			expectedLine: "Run " + deployCommandRunID + " waiting_approval (canary 1 of 3)"},
		{name: "skipped run", outcome: deploymodels.RunOutcome{RunID: deployCommandRunID, Status: deploymodels.RunStatusSkipped, Trigger: deploymodels.RunTriggerSchedule,
			Reason: "run run-20261130T115900-aaaaaa is still running"},
			expectedLine: "Run " + deployCommandRunID + " skipped: run run-20261130T115900-aaaaaa is still running"},
		{name: "run whose notice does not work", outcome: deploymodels.RunOutcome{RunID: deployCommandRunID, Status: deploymodels.RunStatusSucceeded, Trigger: deploymodels.RunTriggerManual,
			Warning: "mcp is not installed"},
			expectedLine: "Run " + deployCommandRunID + " succeeded\nWarning: mcp is not installed."},
	}
	for _, startCase := range startCases {
		t.Run("start: "+startCase.name, func(t *testing.T) {
			deployService := &deployCommandFakeDeployService{outcome: startCase.outcome}

			result := clitest.RunCommand(t, monitorcommands.NewRunsCommand(&deployCommandFakeRunQueryService{}, deployService), "", "start")

			if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != startCase.expectedLine+"\n" {
				t.Errorf("expected %q, got %d and %q", startCase.expectedLine, result.ExitCode, result.Stdout)
			}
			if !reflect.DeepEqual(deployService.startScheduled, []bool{false}) {
				t.Errorf("expected a manual start, got %v", deployService.startScheduled)
			}
		})
	}

	refusedCases := []struct {
		name      string
		arguments []string
	}{
		{name: "limit not a number", arguments: []string{"--limit", "abc"}},
		{name: "list extra argument", arguments: []string{"extra"}},
		{name: "start extra argument", arguments: []string{"start", "extra"}},
	}
	for _, refusedCase := range refusedCases {
		t.Run(refusedCase.name, func(t *testing.T) {
			runQueryService := &deployCommandFakeRunQueryService{runs: deployCommandRuns()}
			deployService := &deployCommandFakeDeployService{}

			result := clitest.RunCommand(t, monitorcommands.NewRunsCommand(runQueryService, deployService), "", refusedCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput || len(runQueryService.limits) != 0 || deployService.totalCalls() != 0 {
				t.Errorf("expected exit 2 before any service call, got %d (%q)", result.ExitCode, result.Stderr)
			}
		})
	}
}
