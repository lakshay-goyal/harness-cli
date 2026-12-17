package simulatecommands_test

// Tests of how `forge simulate` shows a simulation whose planned runs failed (feature 012, slice 3, S06 Part 2).
// This file is new on purpose, apart from the older command tests.

import (
	"strings"
	"testing"

	simulatecommands "harness_cli/internal/cli/simulatecommands"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// simulateCommandRunsFailedRun is a run whose harness exited 4 because none of 24 planned runs worked.
func simulateCommandRunsFailedRun() *verifymodels.SimulationRun {
	run := simulateCommandPassingRun(0)
	run.HarnessExitCode = 4
	run.Layer.Status = sharedmodels.CheckStatusFail
	run.Layer.Simulation.Ledger["fires_planned"] = "24"
	run.Layer.Simulation.Ledger["fires_succeeded"] = "0"
	run.Layer.Simulation.Ledger["fires_failed"] = "24"
	message := "Failed: 0 of 24 runs worked. First problem: step `fetch_news`: http_500: the news source answered 500. 24 runs failed for the same reason."
	run.Assertions = append([]verifymodels.LedgerAssertionResult{{
		ID: verifymodels.AssertionRunsSucceed, Source: verifymodels.AssertionSourceBuiltIn, Status: sharedmodels.CheckStatusFail,
		Observed: "0 of 24 runs worked", Message: message,
	}}, run.Assertions...)
	return run
}

// T6 (S06-104): the command output shows "0 of 24" and the harness exit code 4, no next-step line, and the command
// exits with the existing failed-phase code (6).
func TestSimulateCommandShowsZeroOfTwentyFourAndTheHarnessExitCode(t *testing.T) {
	simulationService := &simulateCommandFakeService{
		run: simulateCommandRunsFailedRun(),
		err: &simulateerrors.ErrSimulationFailed{RunID: simulateCommandRunID, FailedAssertions: 1},
	}

	result := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(simulationService), "")

	if result.ExitCode != sharederrors.ExitCodeCheckFailed {
		t.Errorf("expected exit 6, got %d (%q)", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "0 of 24") {
		t.Errorf("expected 0 of 24 in the output, got:\n%s", result.Stdout)
	}
	if !strings.Contains(result.Stdout, "exit code 4") {
		t.Errorf("expected the harness exit code 4 in the output, got:\n%s", result.Stdout)
	}
	if strings.Contains(result.Stdout, "Next:") || strings.Contains(result.Stdout, "passed") {
		t.Errorf("expected no pass wording and no next-step line, got:\n%s", result.Stdout)
	}
}

// T6 (S06-104): a run whose harness exited 0 does not print an exit code line.
func TestSimulateCommandPassingRunPrintsNoHarnessExitCodeLine(t *testing.T) {
	simulationService := &simulateCommandFakeService{run: simulateCommandPassingRun(1)}

	result := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(simulationService), "")

	if strings.Contains(result.Stdout, "exit code") {
		t.Errorf("expected no exit code line for exit 0, got:\n%s", result.Stdout)
	}
}
