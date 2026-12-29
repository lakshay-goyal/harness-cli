package agenterrors

import (
	"errors"
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// ErrStageFailed is a failed stage as the agent reads it: Text says what went wrong without the run id and the report
// path, so the same failure always has the same text. It has the codes of the error behind it.
type ErrStageFailed struct {
	Text string
	Err  error
}

// NewErrStageFailed creates an ErrStageFailed.
func NewErrStageFailed(text string, err error) error {
	return &ErrStageFailed{Text: text, Err: err}
}

func (e *ErrStageFailed) Error() string { return e.Text }
func (e *ErrStageFailed) Unwrap() error { return e.Err }
func (e *ErrStageFailed) ExitCode() int { return sharederrors.ExitCodeFor(e.Err) }

// ErrorCode is the code of the error behind this one, or "stage_failed" when it has none.
func (e *ErrStageFailed) ErrorCode() string {
	var errorCoder types.ErrorCoder
	if errors.As(e.Err, &errorCoder) {
		return errorCoder.ErrorCode()
	}
	return "stage_failed"
}

// ErrUnknownToolArgument means the model named arguments the tool does not have. The tool did not run.
type ErrUnknownToolArgument struct {
	ToolName     string
	UnknownNames []string
	ValidNames   []string // empty when the tool takes no arguments
}

// NewErrUnknownToolArgument creates an ErrUnknownToolArgument.
func NewErrUnknownToolArgument(toolName string, unknownNames []string, validNames []string) error {
	return &ErrUnknownToolArgument{ToolName: toolName, UnknownNames: unknownNames, ValidNames: validNames}
}

func (e *ErrUnknownToolArgument) Error() string {
	validText := "it takes no arguments"
	if len(e.ValidNames) > 0 {
		validText = "it takes: " + strings.Join(e.ValidNames, ", ")
	}
	return fmt.Sprintf("%s has no argument named %s; %s. Nothing was run", e.ToolName, strings.Join(e.UnknownNames, ", "), validText)
}

func (e *ErrUnknownToolArgument) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrUnknownToolArgument) ErrorCode() string { return ErrorCodeUnknownToolArgument }

// ErrInvalidSpecChange means one change of repair_spec does not have the fields a change has.
type ErrInvalidSpecChange struct {
	ValidFields string
	Err         error
}

// NewErrInvalidSpecChange creates an ErrInvalidSpecChange.
func NewErrInvalidSpecChange(validFields string, err error) error {
	return &ErrInvalidSpecChange{ValidFields: validFields, Err: err}
}

func (e *ErrInvalidSpecChange) Error() string {
	return fmt.Sprintf("%v; a change has only these fields: %s", e.Err, e.ValidFields)
}

func (e *ErrInvalidSpecChange) Unwrap() error     { return e.Err }
func (e *ErrInvalidSpecChange) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrInvalidSpecChange) ErrorCode() string { return "agent_invalid_spec_change" }
