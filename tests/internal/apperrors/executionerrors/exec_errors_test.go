package executionerrors_test

import (
	"errors"
	"testing"

	executionerrors "harness_cli/internal/apperrors/executionerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// T24 (S72 R06, §4.8): every exec error keeps its exit code, error code and message, and wrapping errors unwrap.
func TestExecErrorsHaveExitCodesAndMessages(t *testing.T) {
	cause := errors.New("broken pipe")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error // nil means the error wraps nothing
	}{
		{
			name:              "answer required",
			err:               executionerrors.NewErrExecAnswerRequired("q4", "accounts"),
			expectedExitCode:  sharederrors.ExitCodeInvalidInput,
			expectedErrorCode: "exec_answer_required",
			expectedMessage:   `question "q4" (slot "accounts") needs an answer and has no default; pass --answers <file> or --persona <file>`,
		},
		{
			name:              "persona invalid",
			err:               executionerrors.NewErrExecPersonaInvalid("p.yaml", cause),
			expectedExitCode:  sharederrors.ExitCodeInvalidInput,
			expectedErrorCode: "exec_persona_invalid",
			expectedMessage:   `persona file "p.yaml" cannot be used: broken pipe`,
			expectedCause:     cause,
		},
		{
			name:              "output schema invalid with a cause",
			err:               executionerrors.NewErrExecOutputSchemaInvalid("s.json", "unknown keyword additionalProperties", cause),
			expectedExitCode:  sharederrors.ExitCodeInvalidInput,
			expectedErrorCode: "exec_output_schema_invalid",
			expectedMessage:   `output schema "s.json" is not valid: unknown keyword additionalProperties`,
			expectedCause:     cause,
		},
		{
			name:              "output schema invalid without a cause",
			err:               executionerrors.NewErrExecOutputSchemaInvalid("s.json", "the top-level type must be object", nil),
			expectedExitCode:  sharederrors.ExitCodeInvalidInput,
			expectedErrorCode: "exec_output_schema_invalid",
			expectedMessage:   `output schema "s.json" is not valid: the top-level type must be object`,
		},
		{
			name:              "input not found",
			err:               executionerrors.NewErrExecInputNotFound("persona", "p.yaml"),
			expectedExitCode:  sharederrors.ExitCodeNotFound,
			expectedErrorCode: "exec_input_not_found",
			expectedMessage:   `--persona file "p.yaml" does not exist`,
		},
		{
			name:              "reading input",
			err:               executionerrors.NewErrReadingExecInput("output-schema", "s.json", cause),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "exec_input_read_failed",
			expectedMessage:   `could not read --output-schema file "s.json": broken pipe`,
			expectedCause:     cause,
		},
		{
			name:              "schema mismatch with two problems",
			err:               executionerrors.NewErrExecOutputSchemaMismatch("s.json", 2),
			expectedExitCode:  sharederrors.ExitCodeCheckFailed,
			expectedErrorCode: "exec_output_schema_mismatch",
			expectedMessage:   `the result does not match output schema "s.json" (2 problems)`,
		},
		{
			name:              "schema mismatch with one problem",
			err:               executionerrors.NewErrExecOutputSchemaMismatch("s.json", 1),
			expectedExitCode:  sharederrors.ExitCodeCheckFailed,
			expectedErrorCode: "exec_output_schema_mismatch",
			expectedMessage:   `the result does not match output schema "s.json" (1 problem)`,
		},
		{
			name:              "output failed",
			err:               executionerrors.NewErrExecOutputFailed(cause),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "exec_output_failed",
			expectedMessage:   "could not write to standard output: broken pipe",
			expectedCause:     cause,
		},
		{
			name:              "preparing exec run",
			err:               executionerrors.NewErrPreparingExecRun(cause),
			expectedExitCode:  sharederrors.ExitCodeInternalError,
			expectedErrorCode: "exec_prepare_failed",
			expectedMessage:   "could not prepare the exec run: broken pipe",
			expectedCause:     cause,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)
			var errorCoder types.ErrorCoder
			isErrorCoder := errors.As(testCase.err, &errorCoder)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
			if !isErrorCoder || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, testCase.err)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if testCase.expectedCause != nil && !errors.Is(testCase.err, testCase.expectedCause) {
				t.Errorf("expected the error to unwrap to %v", testCase.expectedCause)
			}
			if testCase.expectedCause == nil && errors.Unwrap(testCase.err) != nil {
				t.Errorf("expected nothing to unwrap, got %v", errors.Unwrap(testCase.err))
			}
		})
	}
}

// T24 (S72 §4.8): the fields of each exec error keep what the caller passed, so callers can read them.
func TestExecErrorsKeepTheirFields(t *testing.T) {
	answerRequiredError := executionerrors.NewErrExecAnswerRequired("q4", "accounts")
	inputNotFoundError := executionerrors.NewErrExecInputNotFound("output-schema", "s.json")
	mismatchError := executionerrors.NewErrExecOutputSchemaMismatch("s.json", 3)

	var answerRequired *executionerrors.ErrExecAnswerRequired
	var inputNotFound *executionerrors.ErrExecInputNotFound
	var mismatch *executionerrors.ErrExecOutputSchemaMismatch
	if !errors.As(answerRequiredError, &answerRequired) || answerRequired.QuestionID != "q4" || answerRequired.Slot != "accounts" {
		t.Errorf("unexpected answer required error %#v", answerRequiredError)
	}
	if !errors.As(inputNotFoundError, &inputNotFound) || inputNotFound.Flag != "output-schema" || inputNotFound.Path != "s.json" {
		t.Errorf("unexpected input not found error %#v", inputNotFoundError)
	}
	if !errors.As(mismatchError, &mismatch) || mismatch.Path != "s.json" || mismatch.FailureCount != 3 {
		t.Errorf("unexpected mismatch error %#v", mismatchError)
	}
}
