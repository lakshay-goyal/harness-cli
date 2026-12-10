package intakeerrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// maxListedIntakeProblems is how many problems an intake error message shows before it adds " …".
const maxListedIntakeProblems = 5

// ErrIntentAlreadySigned means `forge intake` found a signed intent.yaml and will not replace it.
type ErrIntentAlreadySigned struct {
	Location string
}

// NewErrIntentAlreadySigned creates an ErrIntentAlreadySigned for the file location.
func NewErrIntentAlreadySigned(location string) error {
	return &ErrIntentAlreadySigned{Location: location}
}

func (e *ErrIntentAlreadySigned) Error() string {
	return fmt.Sprintf("the intent contract at %s is already signed; edit it and run \"forge intent sign\" again, or delete it to start a new intake", e.Location)
}

func (e *ErrIntentAlreadySigned) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrIntentAlreadySigned) ErrorCode() string { return "intent_already_signed" }

// ErrIntakeDraftIncomplete means the intake saved its draft, but the draft cannot be signed yet.
type ErrIntakeDraftIncomplete struct {
	Location string
	Problems []string
}

// NewErrIntakeDraftIncomplete creates an ErrIntakeDraftIncomplete with a copy of the problems.
func NewErrIntakeDraftIncomplete(location string, problems []string) error {
	return &ErrIntakeDraftIncomplete{Location: location, Problems: copyIntakeProblems(problems)}
}

func (e *ErrIntakeDraftIncomplete) Error() string {
	return fmt.Sprintf("the intent draft was saved to %s but cannot be signed yet (%s", e.Location, describeIntakeProblems(e.Problems))
}

func (e *ErrIntakeDraftIncomplete) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrIntakeDraftIncomplete) ErrorCode() string { return "intake_draft_incomplete" }

// ErrIntentNotSignable means `forge intent sign` found problems that stop the signature.
type ErrIntentNotSignable struct {
	Problems []string
}

// NewErrIntentNotSignable creates an ErrIntentNotSignable with a copy of the problems.
func NewErrIntentNotSignable(problems []string) error {
	return &ErrIntentNotSignable{Problems: copyIntakeProblems(problems)}
}

func (e *ErrIntentNotSignable) Error() string {
	return "cannot sign the intent contract (" + describeIntakeProblems(e.Problems)
}

func (e *ErrIntentNotSignable) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrIntentNotSignable) ErrorCode() string { return "intent_not_signable" }

// ErrIntakeAnswerRejected means an answer was rejected every time it was asked.
type ErrIntakeAnswerRejected struct {
	Slot     string
	Attempts int
	Reason   string
}

// NewErrIntakeAnswerRejected creates an ErrIntakeAnswerRejected.
func NewErrIntakeAnswerRejected(slot string, attempts int, reason string) error {
	return &ErrIntakeAnswerRejected{Slot: slot, Attempts: attempts, Reason: reason}
}

func (e *ErrIntakeAnswerRejected) Error() string {
	return fmt.Sprintf("the answer for %q was not accepted after %d tries: %s", e.Slot, e.Attempts, e.Reason)
}

func (e *ErrIntakeAnswerRejected) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrIntakeAnswerRejected) ErrorCode() string { return "intake_answer_rejected" }

// ErrIntakeCancelled means the user (or a deadline) stopped the intake before the draft was saved.
type ErrIntakeCancelled struct {
	Err error
}

// NewErrIntakeCancelled creates an ErrIntakeCancelled.
func NewErrIntakeCancelled(err error) error {
	return &ErrIntakeCancelled{Err: err}
}

func (e *ErrIntakeCancelled) Error() string {
	return "the intake was cancelled; intent.yaml was not changed"
}

func (e *ErrIntakeCancelled) Unwrap() error     { return e.Err }
func (e *ErrIntakeCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrIntakeCancelled) ErrorCode() string { return "intake_cancelled" }

// ErrIntakeInternal means an internal step of the intake failed (for example making a run id).
type ErrIntakeInternal struct {
	Reason string
	Err    error
}

// NewErrIntakeInternal creates an ErrIntakeInternal.
func NewErrIntakeInternal(reason string, err error) error {
	return &ErrIntakeInternal{Reason: reason, Err: err}
}

func (e *ErrIntakeInternal) Error() string {
	return fmt.Sprintf("the intake failed (%s): %v", e.Reason, e.Err)
}

func (e *ErrIntakeInternal) Unwrap() error     { return e.Err }
func (e *ErrIntakeInternal) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrIntakeInternal) ErrorCode() string { return "intake_internal_error" }

// copyIntakeProblems returns a new slice, so a later change by the caller cannot alter the error.
func copyIntakeProblems(problems []string) []string {
	return append([]string{}, problems...)
}

// describeIntakeProblems writes "<n> problem(s)): <first 5 joined by "; ">", plus " …" when there are more.
func describeIntakeProblems(problems []string) string {
	listed := problems
	if len(listed) > maxListedIntakeProblems {
		listed = listed[:maxListedIntakeProblems]
	}
	description := fmt.Sprintf("%d problem(s)): %s", len(problems), strings.Join(listed, "; "))
	if len(problems) > maxListedIntakeProblems {
		description += " …"
	}
	return description
}
