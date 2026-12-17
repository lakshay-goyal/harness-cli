package builderrors

import (
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrProductCheckUnavailable means one check level could not run because a needed tool or package is missing.
// It is the "not checked" answer, never a failed check and never a pass (S02 errors).
type ErrProductCheckUnavailable struct {
	Level  int
	Reason string
}

// NewErrProductCheckUnavailable creates an ErrProductCheckUnavailable for the whole product check.
func NewErrProductCheckUnavailable(reason string) error {
	return &ErrProductCheckUnavailable{Reason: reason}
}

// NewErrProductCheckUnavailableForLevel creates an ErrProductCheckUnavailable for one check level.
func NewErrProductCheckUnavailableForLevel(level int, reason string) error {
	return &ErrProductCheckUnavailable{Level: level, Reason: reason}
}

func (e *ErrProductCheckUnavailable) Error() string {
	reason := strings.TrimSpace(e.Reason)
	if reason == "" {
		return "not checked: a needed tool or package is unavailable"
	}
	if strings.HasPrefix(strings.ToLower(reason), "not checked") {
		return reason
	}
	return "not checked: " + reason
}

// ExitCode is success: a check that could not run is not a failure (S02 errors).
func (e *ErrProductCheckUnavailable) ExitCode() int     { return sharederrors.ExitCodeSuccess }
func (e *ErrProductCheckUnavailable) ErrorCode() string { return "product_check_unavailable" }
