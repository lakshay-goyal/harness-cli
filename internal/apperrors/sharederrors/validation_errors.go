package sharederrors

import "fmt"

// ErrInvalidInput means a value given by the user is not acceptable.
type ErrInvalidInput struct {
	Field  string
	Reason string
}

// NewErrInvalidInput creates an ErrInvalidInput for one field.
func NewErrInvalidInput(field string, reason string) error {
	return &ErrInvalidInput{Field: field, Reason: reason}
}

func (e *ErrInvalidInput) Error() string {
	return fmt.Sprintf("invalid %s: %s", e.Field, e.Reason)
}

func (e *ErrInvalidInput) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrInvalidInput) ErrorCode() string { return "invalid_input" }
