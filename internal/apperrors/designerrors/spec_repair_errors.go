package designerrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrVariantBlockedByReview means a variant has a reviewer finding of level block and no user override.
type ErrVariantBlockedByReview struct {
	Letter string
	Count  int
}

// NewErrVariantBlockedByReview creates an ErrVariantBlockedByReview.
func NewErrVariantBlockedByReview(letter string, count int) error {
	return &ErrVariantBlockedByReview{Letter: letter, Count: count}
}

func (e *ErrVariantBlockedByReview) Error() string {
	return fmt.Sprintf("variant %q is blocked by %d reviewer finding(s); the user may continue only with a typed reason", e.Letter, e.Count)
}

func (e *ErrVariantBlockedByReview) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrVariantBlockedByReview) ErrorCode() string { return "variant_blocked_by_review" }

// ErrDesignBlockedByReview means the reviewer still blocks a design and no override was given.
type ErrDesignBlockedByReview struct {
	Letter  string
	Summary string
}

// NewErrDesignBlockedByReview creates an ErrDesignBlockedByReview.
func NewErrDesignBlockedByReview(letter string, summary string) error {
	return &ErrDesignBlockedByReview{Letter: letter, Summary: summary}
}

func (e *ErrDesignBlockedByReview) Error() string {
	return fmt.Sprintf("the reviewer blocked variant %q: %s; headless runs stop here and a person may continue only with a typed reason", e.Letter, e.Summary)
}

func (e *ErrDesignBlockedByReview) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrDesignBlockedByReview) ErrorCode() string { return "design_blocked_by_review" }

// ErrSpecRepairInvalid means repair_spec could not parse or apply the change, or the changed spec failed checks.
type ErrSpecRepairInvalid struct {
	Problems []string
}

// NewErrSpecRepairInvalid creates an ErrSpecRepairInvalid listing every problem found.
func NewErrSpecRepairInvalid(problems []string) error {
	return &ErrSpecRepairInvalid{Problems: problems}
}

func (e *ErrSpecRepairInvalid) Error() string {
	return "the design change did not pass checks: " + strings.Join(e.Problems, "; ")
}

func (e *ErrSpecRepairInvalid) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrSpecRepairInvalid) ErrorCode() string { return "spec_repair_failed" }

// ErrSpecRepairNeedsNewSignature means the change would alter a signed promise and needs a new intent signature.
type ErrSpecRepairNeedsNewSignature struct {
	Field  string
	Reason string
}

// NewErrSpecRepairNeedsNewSignature creates an ErrSpecRepairNeedsNewSignature.
func NewErrSpecRepairNeedsNewSignature(field string, reason string) error {
	return &ErrSpecRepairNeedsNewSignature{Field: field, Reason: reason}
}

func (e *ErrSpecRepairNeedsNewSignature) Error() string {
	return fmt.Sprintf("repair_spec refused to change %s: %s; this needs a new signed intent", e.Field, e.Reason)
}

func (e *ErrSpecRepairNeedsNewSignature) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrSpecRepairNeedsNewSignature) ErrorCode() string { return "spec_repair_needs_new_signature" }

// ErrSpecEditedInvalid means a hand-edited spec.yaml failed the same checks a repair runs.
type ErrSpecEditedInvalid struct {
	Problems []string
}

// NewErrSpecEditedInvalid creates an ErrSpecEditedInvalid.
func NewErrSpecEditedInvalid(problems []string) error {
	return &ErrSpecEditedInvalid{Problems: problems}
}

func (e *ErrSpecEditedInvalid) Error() string {
	return "the hand-edited spec.yaml did not pass checks: " + strings.Join(e.Problems, "; ")
}

func (e *ErrSpecEditedInvalid) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrSpecEditedInvalid) ErrorCode() string { return "spec_edited_invalid" }

// ErrorCodeSpecChangeNotConfirmed is the code of ErrSpecChangeNotConfirmed. The agent reads it too.
const ErrorCodeSpecChangeNotConfirmed = "spec_change_not_confirmed"

// ErrSpecChangeNotConfirmed means a change of the design needs a yes that nobody gave: a hand edit of spec.yaml, or a
// repair that the agent proposed. The stage that needed it stopped.
type ErrSpecChangeNotConfirmed struct {
	Change string // which change, for example "the hand edit of spec.yaml"
}

// NewErrSpecChangeNotConfirmed creates an ErrSpecChangeNotConfirmed.
func NewErrSpecChangeNotConfirmed(change string) error {
	return &ErrSpecChangeNotConfirmed{Change: change}
}

func (e *ErrSpecChangeNotConfirmed) Error() string {
	return "nobody confirmed " + e.Change + ", so nothing was run with it"
}

func (e *ErrSpecChangeNotConfirmed) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrSpecChangeNotConfirmed) ErrorCode() string { return ErrorCodeSpecChangeNotConfirmed }
