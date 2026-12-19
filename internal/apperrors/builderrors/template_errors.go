package builderrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrTemplateInvalid means one Forge template folder is broken: a missing file, a spec that is not blocks only,
// or an expected product that is missing or wrong.
type ErrTemplateInvalid struct {
	Template string
	Reason   string
}

// NewErrTemplateInvalid creates an ErrTemplateInvalid.
func NewErrTemplateInvalid(template string, reason string) error {
	return &ErrTemplateInvalid{Template: template, Reason: reason}
}

func (e *ErrTemplateInvalid) Error() string {
	if e.Template == "" {
		return "the template catalogue is invalid: " + e.Reason
	}
	return fmt.Sprintf("template %s is invalid: %s", e.Template, e.Reason)
}

func (e *ErrTemplateInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrTemplateInvalid) ErrorCode() string { return "template_invalid" }
