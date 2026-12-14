package builderrors_test

import (
	"errors"
	"testing"

	builderrors "harness_cli/internal/apperrors/builderrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// T44 (§4.7): each of the 13 build errors has its exit code, error code and message, and the wrapping errors keep
// their cause.
func TestBuildErrorsHaveTheirContractExitCodesAndMessages(t *testing.T) {
	buildCause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{
			name: "misconfigured", err: builderrors.NewErrBuildMisconfigured("ProjectDirectory", "must be an absolute path"),
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "build_misconfigured",
			expectedMessage: "cannot build: ProjectDirectory must be an absolute path",
		},
		{
			name: "write not allowed", err: builderrors.NewErrBuildWriteNotAllowed("prompts/draft.md"),
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "build_write_not_allowed",
			expectedMessage: "the builder may not write prompts/draft.md (check the builder profile's write_allowlist)",
		},
		{
			name: "preparing", err: builderrors.NewErrPreparingBuild(buildCause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "build_prepare_failed",
			expectedMessage: "could not prepare the build: disk full", expectedCause: buildCause,
		},
		{
			name: "saving node body", err: builderrors.NewErrSavingNodeBody("src/nodes/draft/body.ts", buildCause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "node_body_save_failed",
			expectedMessage: "could not write src/nodes/draft/body.ts: disk full", expectedCause: buildCause,
		},
		{
			name: "loading node body", err: builderrors.NewErrLoadingNodeBody("src/nodes/draft/body.ts", buildCause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "node_body_load_failed",
			expectedMessage: "could not read src/nodes/draft/body.ts: disk full", expectedCause: buildCause,
		},
		{
			name: "builder output invalid", err: builderrors.NewErrBuilderOutputInvalid("draft", "body_ts is empty"),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "builder_output_invalid",
			expectedMessage: `the builder's answer for node "draft" is invalid twice: body_ts is empty`,
		},
		{
			name: "builder failed", err: builderrors.NewErrBuilderFailed("draft", buildCause),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "builder_failed",
			expectedMessage: `the builder failed on node "draft": disk full`, expectedCause: buildCause,
		},
		{
			name: "turn limit", err: builderrors.NewErrBuilderTurnLimit("draft"),
			expectedExitCode: sharederrors.ExitCodeBlocked, expectedErrorCode: "builder_turn_limit",
			expectedMessage: `the builder used all its turns on node "draft"`,
		},
		{
			name: "budget exhausted", err: builderrors.NewErrBuilderBudgetExhausted("draft"),
			expectedExitCode: sharederrors.ExitCodeCancelled, expectedErrorCode: "builder_budget_exhausted",
			expectedMessage: `the builder's token budget ran out on node "draft"`,
		},
		{
			name: "cancelled", err: builderrors.NewErrBuildCancelled(buildCause),
			expectedExitCode: sharederrors.ExitCodeCancelled, expectedErrorCode: "build_cancelled",
			expectedMessage: "build cancelled: disk full", expectedCause: buildCause,
		},
		{
			name: "node failed", err: builderrors.NewErrBuildNodeFailed("guard", "mutant duplicate_post is rejected", "guard returned ok"),
			expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedErrorCode: "build_node_failed",
			expectedMessage: `node "guard" failed its L1 tests: mutant duplicate_post is rejected: guard returned ok`,
		},
		{
			name: "inconclusive", err: builderrors.NewErrBuildInconclusive("guard", "no test report"),
			expectedExitCode: sharederrors.ExitCodeBlocked, expectedErrorCode: "build_inconclusive",
			expectedMessage: `node "guard" has no usable L1 result: no test report`,
		},
		{
			name: "infrastructure", err: builderrors.NewErrBuildInfrastructure("guard", "node crashed"),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "build_infra_error",
			expectedMessage: `node "guard" could not be tested: node crashed (retry)`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)
			var errorCoder types.ErrorCoder
			hasErrorCode := errors.As(testCase.err, &errorCoder)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
			if !hasErrorCode || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, errorCoder)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if testCase.expectedCause != nil && !errors.Is(testCase.err, testCase.expectedCause) {
				t.Error("expected the cause to be kept through Unwrap")
			}
		})
	}
}
