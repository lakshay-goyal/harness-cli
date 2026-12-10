package apperrors

import (
	"errors"
	"testing"
)

// Review F07 (spec S41 §4.5): every trajectory eval error keeps its message, exit code and error code.
func TestTrajectoryEvalErrorsKeepTheirContract(t *testing.T) {
	lowerCause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{"node not found", NewErrTrajectoryNodeNotFound("researcher"), ExitCodeNotFound, "trajectory_node_not_found", `no node "researcher" in spec.yaml`, nil},
		{"kind unsupported", NewErrTrajectoryNodeKindUnsupported("fetch", "code"), ExitCodeInvalidInput, "trajectory_node_kind_unsupported", `node "fetch" is kind "code"; trajectory evals need kind agent`, nil},
		{"input missing", NewErrTrajectoryInputMissing("intent.yaml"), ExitCodeNotFound, "trajectory_input_missing", "cannot evaluate: intent.yaml does not exist", nil},
		{"loading failed", NewErrLoadingTrajectoryInputs(lowerCause), ExitCodeInternalError, "trajectory_load_failed", "could not read trajectory eval inputs: disk full", lowerCause},
		{"malformed", NewErrTrajectoryMalformed("run1", 3, "bad data"), ExitCodeInvalidInput, "trajectory_malformed", "run run1 event 3: bad data", nil},
		{"cancelled", NewErrTrajectoryEvalCancelled("researcher", errTrajectoryTestCancelCause), ExitCodeCancelled, "trajectory_eval_cancelled", `trajectory eval of "researcher" was cancelled`, errTrajectoryTestCancelCause},
		{"verdict invalid", NewErrTrajectoryVerdictInvalid("the verdict has 1 entries for 2 steps"), ExitCodeInternalError, "trajectory_verdict_invalid", "the verdict has 1 entries for 2 steps", nil},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var codedError ErrorCoder
			isCoded := errors.As(testCase.err, &codedError)

			if ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, ExitCodeFor(testCase.err))
			}
			if !isCoded || codedError.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, codedError)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if testCase.expectedCause != nil && !errors.Is(testCase.err, testCase.expectedCause) {
				t.Error("expected errors.Is to find the cause through Unwrap")
			}
		})
	}
}

// errTrajectoryTestCancelCause is a stand-in cause for the cancelled error.
var errTrajectoryTestCancelCause = errors.New("context canceled")
