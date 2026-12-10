package designerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrSpecReviewVerdictInvalid means the spec reviewer answered twice with a verdict that breaks the strict schema.
type ErrSpecReviewVerdictInvalid struct {
	Reason string
}

// NewErrSpecReviewVerdictInvalid creates an ErrSpecReviewVerdictInvalid.
func NewErrSpecReviewVerdictInvalid(reason string) error {
	return &ErrSpecReviewVerdictInvalid{Reason: reason}
}

func (e *ErrSpecReviewVerdictInvalid) Error() string {
	return fmt.Sprintf("spec review verdict is invalid: %s", e.Reason)
}

func (e *ErrSpecReviewVerdictInvalid) ExitCode() int {
	return sharederrors.ExitCodeDependencyUnavailable
}
func (e *ErrSpecReviewVerdictInvalid) ErrorCode() string {
	return "spec_review_verdict_invalid"
}
