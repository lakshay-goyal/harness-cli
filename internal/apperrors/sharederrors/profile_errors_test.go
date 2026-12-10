package sharederrors

import (
	"errors"
	"testing"
)

// T33 (R04–R07, R09; spec §4.11): each profile error has its exit code, error code and message, and
// the loading errors keep their cause.
func TestProfileErrorsHaveTheirContractExitCodesAndMessages(t *testing.T) {
	errDiskFull := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{
			name:              "profile not found",
			err:               NewErrProfileNotFound("hacker"),
			expectedExitCode:  ExitCodeNotFound,
			expectedErrorCode: "profile_not_found",
			expectedMessage:   `no agent profile named "hacker" (known: architect, builder, interviewer, judge, researcher, spec_reviewer, verifier)`,
		},
		{
			name:              "invalid profile",
			err:               NewErrInvalidProfile("builder", ".forge/profiles/builder.yaml", []string{"max_turns must be > 0", "model is blank"}),
			expectedExitCode:  ExitCodeInvalidInput,
			expectedErrorCode: "invalid_profile",
			expectedMessage:   `agent profile "builder" in .forge/profiles/builder.yaml is invalid: max_turns must be > 0; model is blank`,
		},
		{
			name:              "loading profile",
			err:               NewErrLoadingProfile("builder", errDiskFull),
			expectedExitCode:  ExitCodeInternalError,
			expectedErrorCode: "loading_profile",
			expectedMessage:   `could not load agent profile "builder": disk full`,
			expectedCause:     errDiskFull,
		},
		{
			name:              "loading system prompt",
			err:               NewErrLoadingSystemPrompt("builder", "builder.md", errDiskFull),
			expectedExitCode:  ExitCodeInternalError,
			expectedErrorCode: "loading_system_prompt",
			expectedMessage:   `could not load system prompt builder.md for profile "builder": disk full`,
			expectedCause:     errDiskFull,
		},
		{
			name:              "loading tool catalog",
			err:               NewErrLoadingToolCatalog(errDiskFull),
			expectedExitCode:  ExitCodeInternalError,
			expectedErrorCode: "loading_tool_catalog",
			expectedMessage:   `could not load the tool catalog: disk full`,
			expectedCause:     errDiskFull,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			exitCode := ExitCodeFor(testCase.err)

			if exitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, exitCode)
			}
			var errorCoder ErrorCoder
			if !errors.As(testCase.err, &errorCoder) || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, testCase.err)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if testCase.expectedCause != nil && !errors.Is(testCase.err, testCase.expectedCause) {
				t.Error("expected the cause to be kept")
			}
		})
	}
}
