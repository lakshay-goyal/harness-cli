package intakeerrors_test

import (
	"errors"
	"testing"

	intakeerrors "harness_cli/internal/apperrors/intakeerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Review F05 (spec S04 §4.5): every intent error keeps its exit code, error code and message,
// because scripts, JSON readers and intake (S29) rely on them.
func TestIntentErrorsKeepTheirContract(t *testing.T) {
	storageCause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{
			name:              "not found",
			err:               intakeerrors.NewErrIntentNotFound("/work/.forge/intent.yaml"),
			expectedExitCode:  sharederrors.ExitCodeNotFound,
			expectedErrorCode: "intent_not_found",
			expectedMessage:   `no intent contract at /work/.forge/intent.yaml; tell Forge your goal in the chat to write one (start_project)`,
		},
		{
			name:              "loading failed",
			err:               intakeerrors.NewErrLoadingIntent(storageCause),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "intent_load_failed",
			expectedMessage:   "could not load the intent contract: disk full",
			expectedCause:     storageCause,
		},
		{
			name:              "saving failed",
			err:               intakeerrors.NewErrSavingIntent(storageCause),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "intent_save_failed",
			expectedMessage:   "could not save the intent contract: disk full",
			expectedCause:     storageCause,
		},
		{
			name:              "malformed",
			err:               intakeerrors.NewErrIntentMalformed("/work/.forge/intent.yaml", storageCause),
			expectedExitCode:  sharederrors.ExitCodeInvalidInput,
			expectedErrorCode: "intent_malformed",
			expectedMessage:   "the intent contract at /work/.forge/intent.yaml is not valid YAML for this Forge: disk full",
			expectedCause:     storageCause,
		},
		{
			name:              "invalid",
			err:               intakeerrors.NewErrIntentInvalid(2),
			expectedExitCode:  sharederrors.ExitCodeInvalidInput,
			expectedErrorCode: "intent_invalid",
			expectedMessage:   `the intent contract has 2 problem(s); ask Forge in the chat to change the answers (start_project with change_answers), then sign again (sign_intent)`,
		},
		{
			name:              "unhashable",
			err:               intakeerrors.NewErrIntentUnhashable(storageCause),
			expectedExitCode:  sharederrors.ExitCodeInvalidInput,
			expectedErrorCode: "intent_unhashable",
			expectedMessage:   "could not compute the intent content hash: disk full",
			expectedCause:     storageCause,
		},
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
