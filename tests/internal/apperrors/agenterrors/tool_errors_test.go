package agenterrors_test

import (
	"errors"
	"testing"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/types"
)

func TestToolErrorsHaveATextACodeAndAnExitCode(t *testing.T) {
	simulationFailed := simulateerrors.NewErrSimulationFailed("run-1", 1)
	unknownField := errors.New(`json: unknown field "node_id"`)
	testCases := []struct {
		name             string
		err              error
		expectedMessage  string
		expectedExitCode int
		expectedCode     string
		expectedCause    error
	}{
		{name: "a failed stage keeps the codes of its cause", err: agenterrors.NewErrStageFailed("the simulation failed", simulationFailed),
			expectedMessage: "the simulation failed", expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedCode: "simulation_failed", expectedCause: simulationFailed},
		{name: "a failed stage with a plain cause", err: agenterrors.NewErrStageFailed("it stopped", unknownField),
			expectedMessage: "it stopped", expectedExitCode: sharederrors.ExitCodeInternalError, expectedCode: "stage_failed", expectedCause: unknownField},
		{name: "unknown arguments of a tool with arguments", err: agenterrors.NewErrUnknownToolArgument("grep_project", []string{"case", "file"}, []string{"glob", "path"}),
			expectedMessage:  "grep_project has no argument named case, file; it takes: glob, path. Nothing was run",
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedCode: "agent_unknown_tool_argument"},
		{name: "an unknown argument of a tool without arguments", err: agenterrors.NewErrUnknownToolArgument("run_verify", []string{"layers"}, nil),
			expectedMessage:  "run_verify has no argument named layers; it takes no arguments. Nothing was run",
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedCode: "agent_unknown_tool_argument"},
		{name: "a change with a wrong field", err: agenterrors.NewErrInvalidSpecChange("op, node", unknownField),
			expectedMessage:  `json: unknown field "node_id"; a change has only these fields: op, node`,
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedCode: "agent_invalid_spec_change", expectedCause: unknownField},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var errorCoder types.ErrorCoder

			hasCode := errors.As(testCase.err, &errorCoder)

			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("Error() = %q, want %q", testCase.err.Error(), testCase.expectedMessage)
			}
			if exitCode := sharederrors.ExitCodeFor(testCase.err); exitCode != testCase.expectedExitCode {
				t.Errorf("exit code = %d, want %d", exitCode, testCase.expectedExitCode)
			}
			if !hasCode || errorCoder.ErrorCode() != testCase.expectedCode {
				t.Errorf("error code = %v, want %q", errorCoder, testCase.expectedCode)
			}
			if testCase.expectedCause != nil && !errors.Is(testCase.err, testCase.expectedCause) {
				t.Errorf("the cause %v is not reachable", testCase.expectedCause)
			}
		})
	}
}
