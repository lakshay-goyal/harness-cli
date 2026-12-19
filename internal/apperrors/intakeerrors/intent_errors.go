package intakeerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrIntentNotFound means there is no intent.yaml yet.
type ErrIntentNotFound struct {
	Location string
}

// NewErrIntentNotFound creates an ErrIntentNotFound for the file location.
func NewErrIntentNotFound(location string) error {
	return &ErrIntentNotFound{Location: location}
}

func (e *ErrIntentNotFound) Error() string {
	return fmt.Sprintf("no intent contract at %s; tell Forge your goal in the chat to write one (start_project)", e.Location)
}

func (e *ErrIntentNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrIntentNotFound) ErrorCode() string { return "intent_not_found" }

// ErrLoadingIntent wraps a storage failure while checking for or reading intent.yaml.
type ErrLoadingIntent struct {
	Err error
}

// NewErrLoadingIntent creates an ErrLoadingIntent.
func NewErrLoadingIntent(err error) error {
	return &ErrLoadingIntent{Err: err}
}

func (e *ErrLoadingIntent) Error() string {
	return fmt.Sprintf("could not load the intent contract: %v", e.Err)
}

func (e *ErrLoadingIntent) Unwrap() error     { return e.Err }
func (e *ErrLoadingIntent) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingIntent) ErrorCode() string { return "intent_load_failed" }

// ErrSavingIntent wraps a storage failure while writing intent.yaml (used by intake, S29).
type ErrSavingIntent struct {
	Err error
}

// NewErrSavingIntent creates an ErrSavingIntent.
func NewErrSavingIntent(err error) error {
	return &ErrSavingIntent{Err: err}
}

func (e *ErrSavingIntent) Error() string {
	return fmt.Sprintf("could not save the intent contract: %v", e.Err)
}

func (e *ErrSavingIntent) Unwrap() error     { return e.Err }
func (e *ErrSavingIntent) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingIntent) ErrorCode() string { return "intent_save_failed" }

// ErrIntentMalformed means intent.yaml is not a YAML intent document this Forge can read.
type ErrIntentMalformed struct {
	Location string
	Err      error
}

// NewErrIntentMalformed creates an ErrIntentMalformed for the file location and the decoder's reason.
func NewErrIntentMalformed(location string, err error) error {
	return &ErrIntentMalformed{Location: location, Err: err}
}

func (e *ErrIntentMalformed) Error() string {
	return fmt.Sprintf("the intent contract at %s is not valid YAML for this Forge: %v", e.Location, e.Err)
}

func (e *ErrIntentMalformed) Unwrap() error     { return e.Err }
func (e *ErrIntentMalformed) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrIntentMalformed) ErrorCode() string { return "intent_malformed" }

// ErrIntentInvalid means the intent contract loads but breaks one or more validation rules.
type ErrIntentInvalid struct {
	ProblemCount int
}

// NewErrIntentInvalid creates an ErrIntentInvalid with the number of problems found.
func NewErrIntentInvalid(problemCount int) error {
	return &ErrIntentInvalid{ProblemCount: problemCount}
}

func (e *ErrIntentInvalid) Error() string {
	return fmt.Sprintf("the intent contract has %d problem(s); ask Forge in the chat to change the answers (start_project with change_answers), then sign again (sign_intent)", e.ProblemCount)
}

func (e *ErrIntentInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrIntentInvalid) ErrorCode() string { return "intent_invalid" }

// ErrIntentUnhashable means the contract cannot be turned into canonical JSON (for example a NaN in settings).
type ErrIntentUnhashable struct {
	Err error
}

// NewErrIntentUnhashable creates an ErrIntentUnhashable.
func NewErrIntentUnhashable(err error) error {
	return &ErrIntentUnhashable{Err: err}
}

func (e *ErrIntentUnhashable) Error() string {
	return fmt.Sprintf("could not compute the intent content hash: %v", e.Err)
}

func (e *ErrIntentUnhashable) Unwrap() error     { return e.Err }
func (e *ErrIntentUnhashable) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrIntentUnhashable) ErrorCode() string { return "intent_unhashable" }

// ErrIntentFileShape means one entry of intent.yaml cannot be converted to or from the model, for example a
// source with both a value and settings. The reason names the field and the entry.
type ErrIntentFileShape struct {
	Reason string
}

// NewErrIntentFileShape creates an ErrIntentFileShape with the reason text.
func NewErrIntentFileShape(reason string) error {
	return &ErrIntentFileShape{Reason: reason}
}

func (e *ErrIntentFileShape) Error() string { return e.Reason }

func (e *ErrIntentFileShape) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrIntentFileShape) ErrorCode() string { return "intent_file_shape_invalid" }
