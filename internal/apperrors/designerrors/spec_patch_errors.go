package designerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrSpecPatchInvalid means a repair patch cannot be parsed or applied to the spec, so nothing changes.
type ErrSpecPatchInvalid struct {
	Reason string
}

// NewErrSpecPatchInvalid creates an ErrSpecPatchInvalid.
func NewErrSpecPatchInvalid(reason string) error {
	return &ErrSpecPatchInvalid{Reason: reason}
}

func (e *ErrSpecPatchInvalid) Error() string {
	return fmt.Sprintf("spec patch is invalid: %s", e.Reason)
}

func (e *ErrSpecPatchInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrSpecPatchInvalid) ErrorCode() string { return "spec_patch_invalid" }
