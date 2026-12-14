package monitorerrors_test

import (
	"errors"
	"testing"

	monitorerrors "harness_cli/internal/apperrors/monitorerrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// errNorthStarErrorsTestCause is the wrapped cause of the north-star error tests.
var errNorthStarErrorsTestCause = errors.New("disk full")

// S74 §4.6 (review F02): every north-star error has its documented error code, exit code and message.
func TestNorthStarErrorsHaveTheDocumentedCodesAndMessages(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedCode     string
		expectedExitCode int
		expectedMessage  string
		expectedCause    error
	}{
		{"project not found", monitorerrors.NewErrNorthStarProjectNotFound("/work/a"), "north_star_project_not_found", sharederrors.ExitCodeNotFound, "no forge project found in /work/a (expected /work/a/.forge/state.json)", nil},
		{"reading project", monitorerrors.NewErrReadingNorthStarProject("/work/a", errNorthStarErrorsTestCause), "north_star_read_failed", sharederrors.ExitCodeInternalError, "could not read the forge project in /work/a: disk full", errNorthStarErrorsTestCause},
		{"read only", monitorerrors.NewErrNorthStarReadOnly(".forge/state.json"), "north_star_read_only", sharederrors.ExitCodeInternalError, "refusing to write .forge/state.json: the north-star metric only reads projects", nil},
		{"no deployed_at", monitorerrors.NewErrNorthStarNoDeployedAt(), "north_star_no_deployed_at", sharederrors.ExitCodeInternalError, "deployment.json has no deployed_at", nil},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			codedError, isCoded := testCase.err.(interface{ ErrorCode() string })

			if !isCoded || codedError.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedCode, testCase.err)
			}
			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(testCase.err))
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if !errors.Is(errors.Unwrap(testCase.err), testCase.expectedCause) {
				t.Errorf("expected Unwrap to give %v, got %v", testCase.expectedCause, errors.Unwrap(testCase.err))
			}
		})
	}
}
