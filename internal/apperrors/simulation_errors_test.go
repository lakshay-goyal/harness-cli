package apperrors

import (
	"errors"
	"testing"
)

// Review B24: every simulation error keeps the exit code, error code and message the user sees.
func TestSimulationErrorsHaveTheirExitCodesAndMessages(t *testing.T) {
	cause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
	}{
		{name: "misconfigured", err: NewErrSimulationMisconfigured("--runs", "must be at least 1"),
			expectedExitCode: ExitCodeInvalidInput, expectedErrorCode: "simulation_misconfigured",
			expectedMessage: "cannot simulate: --runs must be at least 1"},
		{name: "not built", err: NewErrSimulationNotBuilt("/tmp/project"),
			expectedExitCode: ExitCodeGateNotPassed, expectedErrorCode: "simulation_not_built",
			expectedMessage: `no compiled project at /tmp/project (run "forge build" first)`},
		{name: "cancelled", err: NewErrSimulationCancelled(cause),
			expectedExitCode: ExitCodeCancelled, expectedErrorCode: "simulation_cancelled",
			expectedMessage: "simulation cancelled: disk full"},
		{name: "preparing failed", err: NewErrPreparingSimulation(cause),
			expectedExitCode: ExitCodeInternalError, expectedErrorCode: "simulation_prepare_failed",
			expectedMessage: "could not prepare the simulation: disk full"},
		{name: "saving failed", err: NewErrSavingSimulation(cause),
			expectedExitCode: ExitCodeInternalError, expectedErrorCode: "simulation_save_failed",
			expectedMessage: "could not save the simulation: disk full"},
		{name: "loading failed", err: NewErrLoadingSimulation(cause),
			expectedExitCode: ExitCodeInternalError, expectedErrorCode: "simulation_load_failed",
			expectedMessage: "could not load the simulation: disk full"},
		{name: "not found", err: NewErrSimulationNotFound(),
			expectedExitCode: ExitCodeNotFound, expectedErrorCode: "simulation_not_found",
			expectedMessage: `no simulation has run yet (run "forge simulate")`},
		{name: "whole output unreadable", err: NewErrSimulationOutputUnreadable("ledger.json", 0, "bad json"),
			expectedExitCode: ExitCodeInternalError, expectedErrorCode: "simulation_output_unreadable",
			expectedMessage: "cannot read ledger.json: bad json"},
		{name: "one output line unreadable", err: NewErrSimulationOutputUnreadable("ledger.jsonl", 4, "bad json"),
			expectedExitCode: ExitCodeInternalError, expectedErrorCode: "simulation_output_unreadable",
			expectedMessage: "cannot read ledger.jsonl line 4: bad json"},
		{name: "failed", err: NewErrSimulationFailed("sim-1", 2),
			expectedExitCode: ExitCodeCheckFailed, expectedErrorCode: "simulation_failed",
			expectedMessage: "simulation sim-1 failed 2 ledger assertion(s)"},
		{name: "inconclusive", err: NewErrSimulationInconclusive("sim-1", "no ledger"),
			expectedExitCode: ExitCodeBlocked, expectedErrorCode: "simulation_inconclusive",
			expectedMessage: "simulation sim-1 is inconclusive: no ledger"},
		{name: "infrastructure", err: NewErrSimulationInfrastructure("sim-1", "node crashed"),
			expectedExitCode: ExitCodeDependencyUnavailable, expectedErrorCode: "simulation_infra_error",
			expectedMessage: "simulation sim-1 could not finish: node crashed (retry)"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := ExitCodeFor(testCase.err)
			var errorCoder ErrorCoder
			isErrorCoder := errors.As(testCase.err, &errorCoder)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
			if !isErrorCoder || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, testCase.err)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}
}

// Review B24: the simulation errors that wrap a lower-level failure give it back through Unwrap.
func TestSimulationWrappingErrorsUnwrapToTheirCause(t *testing.T) {
	cause := errors.New("disk full")
	wrappingErrors := []error{
		NewErrSimulationCancelled(cause),
		NewErrPreparingSimulation(cause),
		NewErrSavingSimulation(cause),
		NewErrLoadingSimulation(cause),
	}

	for _, wrappingError := range wrappingErrors {
		if !errors.Is(wrappingError, cause) {
			t.Errorf("expected %T to unwrap to its cause", wrappingError)
		}
	}
}
