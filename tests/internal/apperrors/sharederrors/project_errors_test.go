package sharederrors_test

import (
	"context"
	"errors"
	"testing"

	sharederrors "harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// T23 (R01): the cancelled-init error exits with 10, has its own code and keeps the context error.
func TestErrProjectInitCancelledExposesCodesAndMessage(t *testing.T) {
	testCases := []struct {
		name            string
		contextError    error
		expectedMessage string
	}{
		{
			name:            "cancelled",
			contextError:    context.Canceled,
			expectedMessage: "project creation cancelled after the git step; nothing else was written: context canceled",
		},
		{
			name:            "deadline exceeded",
			contextError:    context.DeadlineExceeded,
			expectedMessage: "project creation cancelled after the git step; nothing else was written: context deadline exceeded",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := sharederrors.NewErrProjectInitCancelled(testCase.contextError)

			if actualExitCode := sharederrors.ExitCodeFor(err); actualExitCode != sharederrors.ExitCodeCancelled {
				t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeCancelled, actualExitCode)
			}
			var errorCoder types.ErrorCoder
			if !errors.As(err, &errorCoder) || errorCoder.ErrorCode() != "project_init_cancelled" {
				t.Errorf("expected error code project_init_cancelled, got %v", errorCoder)
			}
			if !errors.Is(err, testCase.contextError) {
				t.Errorf("expected the error to wrap %v", testCase.contextError)
			}
			var cancelledError *sharederrors.ErrProjectInitCancelled
			if !errors.As(err, &cancelledError) {
				t.Errorf("expected *ErrProjectInitCancelled, got %T", err)
			}
			if err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, err.Error())
			}
		})
	}
}
