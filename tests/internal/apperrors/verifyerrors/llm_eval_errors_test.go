package verifyerrors_test

import (
	"errors"
	"testing"

	verifyerrors "harness_cli/internal/apperrors/verifyerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Review F03 (spec S40 §4.7): every llm eval error keeps its exit code, error code and message, and the
// wrapping ones keep their cause, because the verify ladder (S54) and the CLI output rely on them.
func TestLLMEvalErrorsKeepTheirContract(t *testing.T) {
	llmEvalStorageCause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{
			name:              "node not found",
			err:               verifyerrors.NewErrEvalNodeNotFound("draft"),
			expectedExitCode:  sharederrors.ExitCodeNotFound,
			expectedErrorCode: "eval_node_not_found",
			expectedMessage:   `no node "draft" in spec.yaml`,
		},
		{
			name:              "node kind unsupported",
			err:               verifyerrors.NewErrEvalNodeKindUnsupported("publish", "action"),
			expectedExitCode:  sharederrors.ExitCodeInvalidInput,
			expectedErrorCode: "eval_node_kind_unsupported",
			expectedMessage:   `node "publish" is kind "action"; llm evals need kind llm`,
		},
		{
			name:              "input missing",
			err:               verifyerrors.NewErrEvalInputMissing("intent.yaml"),
			expectedExitCode:  sharederrors.ExitCodeNotFound,
			expectedErrorCode: "eval_input_missing",
			expectedMessage:   "cannot evaluate: intent.yaml does not exist",
		},
		{
			name:              "eval set corrupt",
			err:               verifyerrors.NewErrEvalSetCorrupt("evals/draft/cases.jsonl", 3, "duplicate id golden-01"),
			expectedExitCode:  sharederrors.ExitCodeInvalidInput,
			expectedErrorCode: "eval_set_corrupt",
			expectedMessage:   "eval set evals/draft/cases.jsonl line 3: duplicate id golden-01",
		},
		{
			name:              "loading inputs failed",
			err:               verifyerrors.NewErrLoadingEvalInputs(llmEvalStorageCause),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "eval_load_failed",
			expectedMessage:   "could not read eval inputs: disk full",
			expectedCause:     llmEvalStorageCause,
		},
		{
			name:              "saving results failed",
			err:               verifyerrors.NewErrSavingEvalResults(llmEvalStorageCause),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "eval_save_failed",
			expectedMessage:   "could not save eval files: disk full",
			expectedCause:     llmEvalStorageCause,
		},
		{
			name:              "golden cases unavailable",
			err:               verifyerrors.NewErrGoldenCasesUnavailable("draft", "stopped with max_turns"),
			expectedExitCode:  sharederrors.ExitCodeDependencyUnavailable,
			expectedErrorCode: "golden_cases_unavailable",
			expectedMessage:   `could not generate golden cases for "draft": stopped with max_turns`,
		},
		{
			name:              "no valid golden cases",
			err:               verifyerrors.NewErrNoValidGoldenCases("draft", 3),
			expectedExitCode:  sharederrors.ExitCodeCheckFailed,
			expectedErrorCode: "no_valid_golden_cases",
			expectedMessage:   `none of 3 generated golden cases for "draft" were valid`,
		},
		{
			name:              "cancelled",
			err:               verifyerrors.NewErrEvalCancelled("draft", llmEvalStorageCause),
			expectedExitCode:  sharederrors.ExitCodeCancelled,
			expectedErrorCode: "eval_cancelled",
			expectedMessage:   `eval of "draft" was cancelled`,
			expectedCause:     llmEvalStorageCause,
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
			if testCase.expectedCause != nil && !errors.Is(errors.Unwrap(testCase.err), testCase.expectedCause) {
				t.Error("expected errors.Unwrap to return the cause")
			}
		})
	}
}
