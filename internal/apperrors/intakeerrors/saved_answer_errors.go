package intakeerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrSavedAnswers means .forge/answers.json could not be read or written.
type ErrSavedAnswers struct {
	Operation string // "load" or "save"
	Location  string
	Err       error
}

// NewErrSavedAnswers creates an ErrSavedAnswers.
func NewErrSavedAnswers(operation string, location string, err error) error {
	return &ErrSavedAnswers{Operation: operation, Location: location, Err: err}
}

func (e *ErrSavedAnswers) Error() string {
	return fmt.Sprintf("could not %s your saved answers (%s): %v", e.Operation, e.Location, e.Err)
}

func (e *ErrSavedAnswers) Unwrap() error     { return e.Err }
func (e *ErrSavedAnswers) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavedAnswers) ErrorCode() string { return "saved_answers_error" }
