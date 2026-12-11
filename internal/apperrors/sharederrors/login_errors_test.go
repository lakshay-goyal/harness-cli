package sharederrors

import (
	"errors"
	"strings"
	"testing"
)

// Every login error has its exit code, its ErrorCode and a message that tells the user what to do.
func TestLoginErrorsHaveTheirExitAndErrorCodes(t *testing.T) {
	cause := errors.New("underlying cause")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedInMessage string
	}{
		{name: "not logged in", err: NewErrNotLoggedIn("/work/.forge"), expectedExitCode: 7, expectedErrorCode: "not_logged_in", expectedInMessage: "forge login"},
		{name: "key rejected", err: NewErrOpenRouterKeyRejected(401), expectedExitCode: 2, expectedErrorCode: "openrouter_key_rejected", expectedInMessage: "401"},
		{name: "unreachable", err: NewErrOpenRouterUnreachable(cause), expectedExitCode: 9, expectedErrorCode: "openrouter_unreachable", expectedInMessage: "nothing was saved"},
		{name: "saving", err: NewErrSavingCredentials(cause), expectedExitCode: 1, expectedErrorCode: "credentials_save_failed", expectedInMessage: "underlying cause"},
		{name: "loading", err: NewErrLoadingCredentials(cause), expectedExitCode: 1, expectedErrorCode: "credentials_load_failed", expectedInMessage: "forge login"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := ExitCodeFor(testCase.err)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
			var errorCoder ErrorCoder
			if !errors.As(testCase.err, &errorCoder) || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, errorCoder)
			}
			if !strings.Contains(testCase.err.Error(), testCase.expectedInMessage) {
				t.Errorf("expected the message to contain %q, got %q", testCase.expectedInMessage, testCase.err.Error())
			}
		})
	}
}

func TestWrappingLoginErrorsKeepTheirCause(t *testing.T) {
	cause := errors.New("disk full")

	wrappedErrors := []error{NewErrOpenRouterUnreachable(cause), NewErrSavingCredentials(cause), NewErrLoadingCredentials(cause)}

	for _, wrappedError := range wrappedErrors {
		if !errors.Is(wrappedError, cause) {
			t.Errorf("expected %T to unwrap to its cause", wrappedError)
		}
	}
}
