package sharederrors

import (
	"fmt"
	"unicode/utf8"
)

// maxShownExpressionBytes is how much of a bad expression an error message shows.
const maxShownExpressionBytes = 80

// ErrInvalidSchedule means a schedule expression cannot be used.
// Field and Kind hold the names defined in the cron package.
type ErrInvalidSchedule struct {
	Expression string
	Field      string
	Kind       string
	Reason     string
}

// NewErrInvalidSchedule creates an ErrInvalidSchedule for one field of an expression.
func NewErrInvalidSchedule(expression string, field string, kind string, reason string) error {
	return &ErrInvalidSchedule{Expression: expression, Field: field, Kind: kind, Reason: reason}
}

func (e *ErrInvalidSchedule) Error() string {
	// %q escapes control characters, so untrusted text cannot disturb the terminal.
	return fmt.Sprintf("invalid schedule %q: %s: %s", shortenExpression(e.Expression), e.Field, e.Reason)
}

func (e *ErrInvalidSchedule) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrInvalidSchedule) ErrorCode() string { return "invalid_schedule" }

// shortenExpression cuts a long expression at 80 bytes (never inside a character) and adds "…".
func shortenExpression(expression string) string {
	if len(expression) <= maxShownExpressionBytes {
		return expression
	}
	cutPosition := maxShownExpressionBytes
	for cutPosition > 0 && !utf8.RuneStart(expression[cutPosition]) {
		cutPosition--
	}
	return expression[:cutPosition] + "…"
}

// ErrInvalidTimeZone means a time-zone name cannot be used.
type ErrInvalidTimeZone struct {
	Name   string
	Reason string
	Cause  error
}

// NewErrInvalidTimeZone creates an ErrInvalidTimeZone. The cause may be nil.
func NewErrInvalidTimeZone(name string, reason string, cause error) error {
	return &ErrInvalidTimeZone{Name: name, Reason: reason, Cause: cause}
}

func (e *ErrInvalidTimeZone) Error() string {
	return fmt.Sprintf("invalid time zone %q: %s", e.Name, e.Reason)
}

func (e *ErrInvalidTimeZone) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrInvalidTimeZone) ErrorCode() string { return "invalid_time_zone" }
func (e *ErrInvalidTimeZone) Unwrap() error     { return e.Cause }
