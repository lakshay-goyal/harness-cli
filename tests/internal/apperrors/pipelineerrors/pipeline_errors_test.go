package pipelineerrors_test

import (
	"errors"
	"testing"

	pipelineerrors "harness_cli/internal/apperrors/pipelineerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// T47 (S69 §4.6, R03, R15, R16, R17, R01): every pipeline error keeps its exit code, error code and message.
func TestPipelineErrorsHaveTheirExitCodesAndMessages(t *testing.T) {
	cause := errors.New("random source unavailable")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
	}{
		{
			name:              "already started",
			err:               pipelineerrors.NewErrPipelineAlreadyStarted("intake", "running"),
			expectedExitCode:  sharederrors.ExitCodeConflict,
			expectedErrorCode: "pipeline_already_started",
			expectedMessage:   `this project already started (phase intake is running); run "forge resume"`,
		},
		{
			name:              "paused",
			err:               pipelineerrors.NewErrPipelinePaused("design", "variant_picked", `pick a variant with "forge design pick <a|b|c>", then run "forge resume"`),
			expectedExitCode:  sharederrors.ExitCodeGateNotPassed,
			expectedErrorCode: "pipeline_paused",
			expectedMessage:   `paused at design (gate variant_picked not approved): pick a variant with "forge design pick <a|b|c>", then run "forge resume"`,
		},
		{
			name:              "phase blocked",
			err:               pipelineerrors.NewErrPipelinePhaseBlocked("verify", "blocked", "fix budget spent"),
			expectedExitCode:  sharederrors.ExitCodeBlocked,
			expectedErrorCode: "pipeline_phase_blocked",
			expectedMessage:   `phase verify is blocked: fix budget spent; fix it, then run "forge resume"`,
		},
		{
			name:              "cancelled",
			err:               pipelineerrors.NewErrPipelineCancelled("verify"),
			expectedExitCode:  sharederrors.ExitCodeCancelled,
			expectedErrorCode: "pipeline_cancelled",
			expectedMessage:   `pipeline cancelled before verify; run "forge resume" to continue`,
		},
		{
			name:              "preparing",
			err:               pipelineerrors.NewErrPreparingPipeline(cause),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "pipeline_prepare_failed",
			expectedMessage:   "could not prepare the pipeline run: random source unavailable",
		},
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

	t.Run("preparing keeps its cause", func(t *testing.T) {
		err := pipelineerrors.NewErrPreparingPipeline(cause)

		if !errors.Is(err, cause) {
			t.Error("expected the cause to be kept")
		}
	})
}
