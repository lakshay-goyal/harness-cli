package simulateerrors_test

import (
	"errors"
	"testing"

	simulateerrors "harness_cli/internal/apperrors/simulateerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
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
		{name: "misconfigured", err: simulateerrors.NewErrSimulationMisconfigured("--runs", "must be at least 1"),
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "simulation_misconfigured",
			expectedMessage: "cannot simulate: --runs must be at least 1"},
		{name: "not built", err: simulateerrors.NewErrSimulationNotBuilt("/tmp/project"),
			expectedExitCode: sharederrors.ExitCodeGateNotPassed, expectedErrorCode: "simulation_not_built",
			expectedMessage: `no compiled project at /tmp/project yet; build the workflow first (run_build)`},
		{name: "cancelled", err: simulateerrors.NewErrSimulationCancelled(cause),
			expectedExitCode: sharederrors.ExitCodeCancelled, expectedErrorCode: "simulation_cancelled",
			expectedMessage: "simulation cancelled: disk full"},
		{name: "preparing failed", err: simulateerrors.NewErrPreparingSimulation(cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "simulation_prepare_failed",
			expectedMessage: "could not prepare the simulation: disk full"},
		{name: "saving failed", err: simulateerrors.NewErrSavingSimulation(cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "simulation_save_failed",
			expectedMessage: "could not save the simulation: disk full"},
		{name: "loading failed", err: simulateerrors.NewErrLoadingSimulation(cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "simulation_load_failed",
			expectedMessage: "could not load the simulation: disk full"},
		{name: "not found", err: simulateerrors.NewErrSimulationNotFound(),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "simulation_not_found",
			expectedMessage: `no simulation has run yet; run the simulation first (run_simulation)`},
		{name: "whole output unreadable", err: simulateerrors.NewErrSimulationOutputUnreadable("ledger.json", 0, "bad json"),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "simulation_output_unreadable",
			expectedMessage: "cannot read ledger.json: bad json"},
		{name: "one output line unreadable", err: simulateerrors.NewErrSimulationOutputUnreadable("ledger.jsonl", 4, "bad json"),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "simulation_output_unreadable",
			expectedMessage: "cannot read ledger.jsonl line 4: bad json"},
		{name: "failed", err: simulateerrors.NewErrSimulationFailed("sim-1", 2),
			expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedErrorCode: "simulation_failed",
			expectedMessage: "simulation sim-1 failed 2 ledger assertion(s)"},
		{name: "inconclusive", err: simulateerrors.NewErrSimulationInconclusive("sim-1", "no ledger"),
			expectedExitCode: sharederrors.ExitCodeBlocked, expectedErrorCode: "simulation_inconclusive",
			expectedMessage: "simulation sim-1 is inconclusive: no ledger"},
		{name: "infrastructure", err: simulateerrors.NewErrSimulationInfrastructure("sim-1", "node crashed"),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "simulation_infra_error",
			expectedMessage: "simulation sim-1 could not finish: node crashed (retry)"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)
			var errorCoder types.ErrorCoder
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
		simulateerrors.NewErrSimulationCancelled(cause),
		simulateerrors.NewErrPreparingSimulation(cause),
		simulateerrors.NewErrSavingSimulation(cause),
		simulateerrors.NewErrLoadingSimulation(cause),
	}

	for _, wrappingError := range wrappingErrors {
		if !errors.Is(wrappingError, cause) {
			t.Errorf("expected %T to unwrap to its cause", wrappingError)
		}
	}
}
