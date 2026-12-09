package apperrors

import (
	"errors"
	"testing"
)

// Review F10 (spec S58 §4.9): every agent eval error keeps its exit code, error code and message.
func TestAgentEvalErrorsKeepTheirContract(t *testing.T) {
	agentEvalCause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{
			name:              "invalid request",
			err:               NewErrAgentEvalInvalid("run_id", "run_id must start with agent-eval-"),
			expectedExitCode:  ExitCodeInvalidInput,
			expectedErrorCode: "agent_eval_invalid",
			expectedMessage:   "agent eval request is invalid: run_id must start with agent-eval-",
		},
		{
			name:              "run failed without a cause",
			err:               NewErrAgentEvalRunFailed("agent-eval-x", "node exited with code 3", nil),
			expectedExitCode:  ExitCodeDependencyUnavailable,
			expectedErrorCode: "agent_eval_run_failed",
			expectedMessage:   "agent eval run agent-eval-x failed: node exited with code 3; retry",
		},
		{
			name:              "run failed with a cause",
			err:               NewErrAgentEvalRunFailed("agent-eval-x", "could not create the sandbox", agentEvalCause),
			expectedExitCode:  ExitCodeDependencyUnavailable,
			expectedErrorCode: "agent_eval_run_failed",
			expectedMessage:   "agent eval run agent-eval-x failed: could not create the sandbox (disk full); retry",
			expectedCause:     agentEvalCause,
		},
		{
			name:              "misconfigured",
			err:               NewErrAgentEvalMisconfigured("NodeRunner"),
			expectedExitCode:  ExitCodeInternalError,
			expectedErrorCode: "agent_eval_misconfigured",
			expectedMessage:   "agent eval runner is not wired: NodeRunner is missing",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, ExitCodeFor(testCase.err))
			}
			var codedError ErrorCoder
			if !errors.As(testCase.err, &codedError) || codedError.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, codedError)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if testCase.expectedCause != nil && !errors.Is(testCase.err, testCase.expectedCause) {
				t.Errorf("expected the cause to stay reachable")
			}
		})
	}
}
