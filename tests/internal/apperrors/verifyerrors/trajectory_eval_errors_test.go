package verifyerrors_test

import (
	"errors"
	"testing"

	verifyerrors "harness_cli/internal/apperrors/verifyerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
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
		{"node not found", verifyerrors.NewErrTrajectoryNodeNotFound("researcher"), sharederrors.ExitCodeNotFound, "trajectory_node_not_found", `no node "researcher" in spec.yaml`, nil},
		{"kind unsupported", verifyerrors.NewErrTrajectoryNodeKindUnsupported("fetch", "code"), sharederrors.ExitCodeInvalidInput, "trajectory_node_kind_unsupported", `node "fetch" is kind "code"; trajectory evals need kind agent`, nil},
		{"input missing", verifyerrors.NewErrTrajectoryInputMissing("intent.yaml"), sharederrors.ExitCodeNotFound, "trajectory_input_missing", "cannot evaluate: intent.yaml does not exist", nil},
		{"loading failed", verifyerrors.NewErrLoadingTrajectoryInputs(lowerCause), sharederrors.ExitCodeInternalError, "trajectory_load_failed", "could not read trajectory eval inputs: disk full", lowerCause},
		{"malformed", verifyerrors.NewErrTrajectoryMalformed("run1", 3, "bad data"), sharederrors.ExitCodeInvalidInput, "trajectory_malformed", "run run1 event 3: bad data", nil},
		{"cancelled", verifyerrors.NewErrTrajectoryEvalCancelled("researcher", errTrajectoryTestCancelCause), sharederrors.ExitCodeCancelled, "trajectory_eval_cancelled", `trajectory eval of "researcher" was cancelled`, errTrajectoryTestCancelCause},
		{"verdict invalid", verifyerrors.NewErrTrajectoryVerdictInvalid("the verdict has 1 entries for 2 steps"), sharederrors.ExitCodeInternalError, "trajectory_verdict_invalid", "the verdict has 1 entries for 2 steps", nil},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var codedError types.ErrorCoder
			isCoded := errors.As(testCase.err, &codedError)

			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(testCase.err))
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
