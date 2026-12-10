package executionerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrExecAnswerRequired means `forge exec` ran without --answers or --persona and met a question with no default.
type ErrExecAnswerRequired struct {
	QuestionID string
	Slot       string
}

// NewErrExecAnswerRequired creates an ErrExecAnswerRequired.
func NewErrExecAnswerRequired(questionID string, slot string) error {
	return &ErrExecAnswerRequired{QuestionID: questionID, Slot: slot}
}

func (e *ErrExecAnswerRequired) Error() string {
	return fmt.Sprintf("question %q (slot %q) needs an answer and has no default; pass --answers <file> or --persona <file>", e.QuestionID, e.Slot)
}

func (e *ErrExecAnswerRequired) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrExecAnswerRequired) ErrorCode() string { return "exec_answer_required" }

// ErrExecPersonaInvalid means the --persona file could not be read, parsed or checked.
type ErrExecPersonaInvalid struct {
	Path string
	Err  error
}

// NewErrExecPersonaInvalid creates an ErrExecPersonaInvalid.
func NewErrExecPersonaInvalid(path string, err error) error {
	return &ErrExecPersonaInvalid{Path: path, Err: err}
}

func (e *ErrExecPersonaInvalid) Error() string {
	return fmt.Sprintf("persona file %q cannot be used: %v", e.Path, e.Err)
}

func (e *ErrExecPersonaInvalid) Unwrap() error     { return e.Err }
func (e *ErrExecPersonaInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrExecPersonaInvalid) ErrorCode() string { return "exec_persona_invalid" }

// ErrExecOutputSchemaInvalid means the --output-schema file is not a JSON Schema in Forge's subset.
type ErrExecOutputSchemaInvalid struct {
	Path   string
	Reason string
	Err    error // may be nil
}

// NewErrExecOutputSchemaInvalid creates an ErrExecOutputSchemaInvalid. err may be nil.
func NewErrExecOutputSchemaInvalid(path string, reason string, err error) error {
	return &ErrExecOutputSchemaInvalid{Path: path, Reason: reason, Err: err}
}

func (e *ErrExecOutputSchemaInvalid) Error() string {
	return fmt.Sprintf("output schema %q is not valid: %s", e.Path, e.Reason)
}

func (e *ErrExecOutputSchemaInvalid) Unwrap() error     { return e.Err }
func (e *ErrExecOutputSchemaInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrExecOutputSchemaInvalid) ErrorCode() string { return "exec_output_schema_invalid" }

// ErrExecInputNotFound means a file named by a `forge exec` flag does not exist.
type ErrExecInputNotFound struct {
	Flag string
	Path string
}

// NewErrExecInputNotFound creates an ErrExecInputNotFound.
func NewErrExecInputNotFound(flag string, path string) error {
	return &ErrExecInputNotFound{Flag: flag, Path: path}
}

func (e *ErrExecInputNotFound) Error() string {
	return fmt.Sprintf("--%s file %q does not exist", e.Flag, e.Path)
}

func (e *ErrExecInputNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrExecInputNotFound) ErrorCode() string { return "exec_input_not_found" }

// ErrReadingExecInput wraps a lower-level failure while reading a file named by a `forge exec` flag.
type ErrReadingExecInput struct {
	Flag string
	Path string
	Err  error
}

// NewErrReadingExecInput creates an ErrReadingExecInput.
func NewErrReadingExecInput(flag string, path string, err error) error {
	return &ErrReadingExecInput{Flag: flag, Path: path, Err: err}
}

func (e *ErrReadingExecInput) Error() string {
	return fmt.Sprintf("could not read --%s file %q: %v", e.Flag, e.Path, e.Err)
}

func (e *ErrReadingExecInput) Unwrap() error     { return e.Err }
func (e *ErrReadingExecInput) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrReadingExecInput) ErrorCode() string { return "exec_input_read_failed" }

// ErrExecOutputSchemaMismatch means the result of `forge exec` does not match the --output-schema file.
type ErrExecOutputSchemaMismatch struct {
	Path         string
	FailureCount int
}

// NewErrExecOutputSchemaMismatch creates an ErrExecOutputSchemaMismatch.
func NewErrExecOutputSchemaMismatch(path string, failureCount int) error {
	return &ErrExecOutputSchemaMismatch{Path: path, FailureCount: failureCount}
}

func (e *ErrExecOutputSchemaMismatch) Error() string {
	problemWord := "problems"
	if e.FailureCount == 1 {
		problemWord = "problem"
	}
	return fmt.Sprintf("the result does not match output schema %q (%d %s)", e.Path, e.FailureCount, problemWord)
}

func (e *ErrExecOutputSchemaMismatch) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrExecOutputSchemaMismatch) ErrorCode() string { return "exec_output_schema_mismatch" }

// ErrExecOutputFailed means `forge exec` could not write its JSON lines to standard output.
type ErrExecOutputFailed struct {
	Err error
}

// NewErrExecOutputFailed creates an ErrExecOutputFailed.
func NewErrExecOutputFailed(err error) error {
	return &ErrExecOutputFailed{Err: err}
}

func (e *ErrExecOutputFailed) Error() string {
	return fmt.Sprintf("could not write to standard output: %v", e.Err)
}

func (e *ErrExecOutputFailed) Unwrap() error     { return e.Err }
func (e *ErrExecOutputFailed) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrExecOutputFailed) ErrorCode() string { return "exec_output_failed" }

// ErrPreparingExecRun means `forge exec` could not make its run id before starting.
type ErrPreparingExecRun struct {
	Err error
}

// NewErrPreparingExecRun creates an ErrPreparingExecRun.
func NewErrPreparingExecRun(err error) error {
	return &ErrPreparingExecRun{Err: err}
}

func (e *ErrPreparingExecRun) Error() string {
	return fmt.Sprintf("could not prepare the exec run: %v", e.Err)
}

func (e *ErrPreparingExecRun) Unwrap() error     { return e.Err }
func (e *ErrPreparingExecRun) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrPreparingExecRun) ErrorCode() string { return "exec_prepare_failed" }
