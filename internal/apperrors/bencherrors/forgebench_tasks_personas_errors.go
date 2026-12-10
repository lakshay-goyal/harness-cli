package bencherrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrPersonaInvalid means a ForgeBench persona breaks one of the CheckPersona rules.
type ErrPersonaInvalid struct {
	PersonaID string
	Reason    string
}

// NewErrPersonaInvalid creates an ErrPersonaInvalid.
func NewErrPersonaInvalid(personaID string, reason string) error {
	return &ErrPersonaInvalid{PersonaID: personaID, Reason: reason}
}

func (e *ErrPersonaInvalid) Error() string {
	return fmt.Sprintf("persona %q is not valid: %s", e.PersonaID, e.Reason)
}

func (e *ErrPersonaInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrPersonaInvalid) ErrorCode() string { return "persona_invalid" }

// ErrBenchTaskFileInvalid means a ForgeBench task, persona or reference spec file exists but cannot be used.
// Path is the slash path inside the task tree; Err is the decode error, when there is one.
type ErrBenchTaskFileInvalid struct {
	Path   string
	Reason string
	Err    error
}

// NewErrBenchTaskFileInvalid creates an ErrBenchTaskFileInvalid. cause may be nil.
func NewErrBenchTaskFileInvalid(path string, reason string, cause error) error {
	return &ErrBenchTaskFileInvalid{Path: path, Reason: reason, Err: cause}
}

func (e *ErrBenchTaskFileInvalid) Error() string {
	return fmt.Sprintf("%s: %s", e.Path, e.Reason)
}

func (e *ErrBenchTaskFileInvalid) Unwrap() error     { return e.Err }
func (e *ErrBenchTaskFileInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrBenchTaskFileInvalid) ErrorCode() string { return "bench_task_file_invalid" }

// ErrPersonaGateOverride means a persona's gates block lists an _override gate, which a persona may never approve.
type ErrPersonaGateOverride struct {
	PersonaID string
	Gate      string
}

// NewErrPersonaGateOverride creates an ErrPersonaGateOverride.
func NewErrPersonaGateOverride(personaID string, gate string) error {
	return &ErrPersonaGateOverride{PersonaID: personaID, Gate: gate}
}

func (e *ErrPersonaGateOverride) Error() string {
	return fmt.Sprintf("persona %q lists override gate %q; a persona never approves an override", e.PersonaID, e.Gate)
}

func (e *ErrPersonaGateOverride) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrPersonaGateOverride) ErrorCode() string { return "persona_gate_override" }

// ErrPersonaGateUnanswered means a persona was asked a gate it has no safe answer for (the run pauses, exit 5).
type ErrPersonaGateUnanswered struct {
	PersonaID string
	Gate      string
	Reason    string
}

// NewErrPersonaGateUnanswered creates an ErrPersonaGateUnanswered.
func NewErrPersonaGateUnanswered(personaID string, gate string, reason string) error {
	return &ErrPersonaGateUnanswered{PersonaID: personaID, Gate: gate, Reason: reason}
}

func (e *ErrPersonaGateUnanswered) Error() string {
	return fmt.Sprintf("persona %q cannot answer gate %q: %s", e.PersonaID, e.Gate, e.Reason)
}

func (e *ErrPersonaGateUnanswered) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrPersonaGateUnanswered) ErrorCode() string { return "persona_gate_unanswered" }
