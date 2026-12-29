package sharederrors

import (
	"encoding/json"
	"fmt"

	"harness_cli/internal/program"
)

// ErrSidecarUnavailable means a sidecar could not be started or did not finish its handshake.
type ErrSidecarUnavailable struct {
	Language string
	Reason   string
	Cause    error
}

// NewErrSidecarUnavailable creates an ErrSidecarUnavailable.
func NewErrSidecarUnavailable(language string, reason string, cause error) error {
	return &ErrSidecarUnavailable{Language: language, Reason: reason, Cause: cause}
}

func (e *ErrSidecarUnavailable) Error() string {
	return fmt.Sprintf("the %s sidecar is unavailable: %s", e.Language, e.Reason)
}

func (e *ErrSidecarUnavailable) Unwrap() error     { return e.Cause }
func (e *ErrSidecarUnavailable) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrSidecarUnavailable) ErrorCode() string { return "sidecar_unavailable" }

// ErrSidecarProtocolMismatch means the sidecar's hello answer does not match what Forge expects.
type ErrSidecarProtocolMismatch struct {
	Language string
	Field    string
	Expected string
	Got      string
}

// NewErrSidecarProtocolMismatch creates an ErrSidecarProtocolMismatch.
func NewErrSidecarProtocolMismatch(language string, field string, expected string, got string) error {
	return &ErrSidecarProtocolMismatch{Language: language, Field: field, Expected: expected, Got: got}
}

func (e *ErrSidecarProtocolMismatch) Error() string {
	return fmt.Sprintf("the %s sidecar speaks a different protocol: %s is %q, expected %q", e.Language, e.Field, e.Got, e.Expected)
}

func (e *ErrSidecarProtocolMismatch) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrSidecarProtocolMismatch) ErrorCode() string { return "sidecar_protocol_mismatch" }

// ErrSidecarCrashed means the sidecar process stopped while the client was open.
// ExitStatus is -1 when a signal killed the process. LastOutput holds the last lines of its stderr, or "".
type ErrSidecarCrashed struct {
	Language   string
	ExitStatus int
	LastOutput string
	Cause      error
}

// NewErrSidecarCrashed creates an ErrSidecarCrashed.
func NewErrSidecarCrashed(language string, exitStatus int, cause error) error {
	return &ErrSidecarCrashed{Language: language, ExitStatus: exitStatus, Cause: cause}
}

// NewErrSidecarCrashedWithOutput creates an ErrSidecarCrashed that also names the last lines the process wrote.
func NewErrSidecarCrashedWithOutput(language string, exitStatus int, lastOutput string, cause error) error {
	return &ErrSidecarCrashed{Language: language, ExitStatus: exitStatus, LastOutput: lastOutput, Cause: cause}
}

func (e *ErrSidecarCrashed) Error() string {
	return fmt.Sprintf("the %s sidecar stopped unexpectedly (%s)", e.Language, e.HowItEnded())
}

// HowItEnded says how the process ended and, when it wrote something, what it wrote last.
func (e *ErrSidecarCrashed) HowItEnded() string {
	ending := "killed by a signal"
	if e.ExitStatus >= 0 {
		ending = fmt.Sprintf("exit status %d", e.ExitStatus)
	}
	if e.LastOutput == "" {
		return ending
	}
	return ending + ", last output: " + e.LastOutput
}

func (e *ErrSidecarCrashed) Unwrap() error     { return e.Cause }
func (e *ErrSidecarCrashed) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrSidecarCrashed) ErrorCode() string { return "sidecar_crashed" }

// ErrSidecarProtocolViolation means the sidecar sent something the protocol does not allow.
type ErrSidecarProtocolViolation struct {
	Language string
	Reason   string
}

// NewErrSidecarProtocolViolation creates an ErrSidecarProtocolViolation.
func NewErrSidecarProtocolViolation(language string, reason string) error {
	return &ErrSidecarProtocolViolation{Language: language, Reason: reason}
}

func (e *ErrSidecarProtocolViolation) Error() string {
	return fmt.Sprintf("the %s sidecar broke the protocol: %s", e.Language, e.Reason)
}

func (e *ErrSidecarProtocolViolation) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrSidecarProtocolViolation) ErrorCode() string { return "sidecar_protocol_violation" }

// ErrSidecarClosed means a call was made on a sidecar client that is closed or closing.
type ErrSidecarClosed struct {
	Language string
}

// NewErrSidecarClosed creates an ErrSidecarClosed.
func NewErrSidecarClosed(language string) error {
	return &ErrSidecarClosed{Language: language}
}

func (e *ErrSidecarClosed) Error() string {
	return fmt.Sprintf("the %s sidecar is closed", e.Language)
}

func (e *ErrSidecarClosed) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSidecarClosed) ErrorCode() string { return "sidecar_closed" }

// ErrSidecarHomeUnknown means the sidecar folder cannot be found because Forge's working directory is unknown.
type ErrSidecarHomeUnknown struct {
	Cause error
}

// NewErrSidecarHomeUnknown creates an ErrSidecarHomeUnknown.
func NewErrSidecarHomeUnknown(cause error) error {
	return &ErrSidecarHomeUnknown{Cause: cause}
}

func (e *ErrSidecarHomeUnknown) Error() string {
	return fmt.Sprintf("could not find the sidecar folder: the working directory is unknown: %v", e.Cause)
}

func (e *ErrSidecarHomeUnknown) Unwrap() error     { return e.Cause }
func (e *ErrSidecarHomeUnknown) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSidecarHomeUnknown) ErrorCode() string { return "sidecar_home_unknown" }

// ErrSidecarCallTimedOut means the deadline of a sidecar call passed before its answer came.
type ErrSidecarCallTimedOut struct {
	Method string
	Cause  error
}

// NewErrSidecarCallTimedOut creates an ErrSidecarCallTimedOut.
func NewErrSidecarCallTimedOut(method string, cause error) error {
	return &ErrSidecarCallTimedOut{Method: method, Cause: cause}
}

func (e *ErrSidecarCallTimedOut) Error() string {
	return fmt.Sprintf("the sidecar call %s timed out", e.Method)
}

func (e *ErrSidecarCallTimedOut) Unwrap() error     { return e.Cause }
func (e *ErrSidecarCallTimedOut) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrSidecarCallTimedOut) ErrorCode() string { return "sidecar_call_timed_out" }

// ErrSidecarCallCancelled means the context of a sidecar call was cancelled.
type ErrSidecarCallCancelled struct {
	Method string
	Cause  error
}

// NewErrSidecarCallCancelled creates an ErrSidecarCallCancelled.
func NewErrSidecarCallCancelled(method string, cause error) error {
	return &ErrSidecarCallCancelled{Method: method, Cause: cause}
}

func (e *ErrSidecarCallCancelled) Error() string {
	return fmt.Sprintf("the sidecar call %s was cancelled", e.Method)
}

func (e *ErrSidecarCallCancelled) Unwrap() error     { return e.Cause }
func (e *ErrSidecarCallCancelled) ExitCode() int     { return ExitCodeCancelled }
func (e *ErrSidecarCallCancelled) ErrorCode() string { return "sidecar_call_cancelled" }

// ErrSidecarMessageTooLarge means an outgoing message is longer than the line limit.
type ErrSidecarMessageTooLarge struct {
	Method string
	Size   int
	Limit  int
}

// NewErrSidecarMessageTooLarge creates an ErrSidecarMessageTooLarge.
func NewErrSidecarMessageTooLarge(method string, size int, limit int) error {
	return &ErrSidecarMessageTooLarge{Method: method, Size: size, Limit: limit}
}

func (e *ErrSidecarMessageTooLarge) Error() string {
	return fmt.Sprintf("the sidecar call %s is too large: %d bytes, the limit is %d", e.Method, e.Size, e.Limit)
}

func (e *ErrSidecarMessageTooLarge) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSidecarMessageTooLarge) ErrorCode() string { return "sidecar_message_too_large" }

// ErrCapabilityNotSupported means the sidecar does not offer the method that was called. The message gives the setup
// fix; Capability keeps the technical method name for the log.
type ErrCapabilityNotSupported struct {
	Language   string
	Capability string
	// Fix is the command shown after "Run:", computed with the full running-program path at construction.
	Fix string
}

// NewErrCapabilityNotSupported creates an ErrCapabilityNotSupported with the full running-program fix computed now.
func NewErrCapabilityNotSupported(language string, capability string) error {
	return &ErrCapabilityNotSupported{Language: language, Capability: capability, Fix: program.Command("login")}
}

func (e *ErrCapabilityNotSupported) Error() string {
	fix := e.Fix
	if fix == "" {
		fix = "forge login"
	}
	return "Forge's AI helper is not installed completely. Run: " + fix
}

func (e *ErrCapabilityNotSupported) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrCapabilityNotSupported) ErrorCode() string { return "capability_not_supported" }

// ErrSidecarRunAborted means the sidecar answered a call with error -32002 (the run was aborted).
// Data is the response's error.data exactly as received (nil when absent); it is never printed.
type ErrSidecarRunAborted struct {
	Method  string
	Message string
	Data    json.RawMessage
}

// NewErrSidecarRunAborted creates an ErrSidecarRunAborted.
func NewErrSidecarRunAborted(method string, message string, data json.RawMessage) error {
	return &ErrSidecarRunAborted{Method: method, Message: message, Data: data}
}

func (e *ErrSidecarRunAborted) Error() string {
	return fmt.Sprintf("the sidecar call %s was aborted: %s", e.Method, e.Message)
}

// ErrorData returns the response's error.data, or nil when it had none.
func (e *ErrSidecarRunAborted) ErrorData() json.RawMessage { return e.Data }
func (e *ErrSidecarRunAborted) ExitCode() int              { return ExitCodeCancelled }
func (e *ErrSidecarRunAborted) ErrorCode() string          { return "sidecar_run_aborted" }

// ErrSidecarUpstream means the sidecar answered a call with error -32003 (its SDK failed).
// Data is the response's error.data exactly as received (nil when absent); it is never printed.
type ErrSidecarUpstream struct {
	Method  string
	Message string
	Data    json.RawMessage
}

// NewErrSidecarUpstream creates an ErrSidecarUpstream.
func NewErrSidecarUpstream(method string, message string, data json.RawMessage) error {
	return &ErrSidecarUpstream{Method: method, Message: message, Data: data}
}

func (e *ErrSidecarUpstream) Error() string {
	return fmt.Sprintf("the sidecar call %s failed upstream: %s", e.Method, e.Message)
}

// ErrorData returns the response's error.data, or nil when it had none.
func (e *ErrSidecarUpstream) ErrorData() json.RawMessage { return e.Data }
func (e *ErrSidecarUpstream) ExitCode() int              { return ExitCodeDependencyUnavailable }
func (e *ErrSidecarUpstream) ErrorCode() string          { return "sidecar_upstream_error" }

// ErrSidecarBudgetExceeded means the sidecar answered a call with error -32004 (the budget ran out).
// Data is the response's error.data exactly as received (nil when absent); it is never printed.
type ErrSidecarBudgetExceeded struct {
	Method  string
	Message string
	Data    json.RawMessage
}

// NewErrSidecarBudgetExceeded creates an ErrSidecarBudgetExceeded.
func NewErrSidecarBudgetExceeded(method string, message string, data json.RawMessage) error {
	return &ErrSidecarBudgetExceeded{Method: method, Message: message, Data: data}
}

func (e *ErrSidecarBudgetExceeded) Error() string {
	return fmt.Sprintf("the sidecar call %s went over its budget: %s", e.Method, e.Message)
}

// ErrorData returns the response's error.data, or nil when it had none.
func (e *ErrSidecarBudgetExceeded) ErrorData() json.RawMessage { return e.Data }
func (e *ErrSidecarBudgetExceeded) ExitCode() int              { return ExitCodeCancelled }
func (e *ErrSidecarBudgetExceeded) ErrorCode() string          { return "sidecar_budget_exceeded" }

// ErrSidecarCallFailed means the sidecar answered a call with any other error code.
// Data is the response's error.data exactly as received (nil when absent); it is never printed.
type ErrSidecarCallFailed struct {
	Method  string
	Message string
	Code    int
	Data    json.RawMessage
}

// NewErrSidecarCallFailed creates an ErrSidecarCallFailed.
func NewErrSidecarCallFailed(method string, message string, code int, data json.RawMessage) error {
	return &ErrSidecarCallFailed{Method: method, Message: message, Code: code, Data: data}
}

func (e *ErrSidecarCallFailed) Error() string {
	return fmt.Sprintf("the sidecar call %s failed with code %d: %s", e.Method, e.Code, e.Message)
}

// ErrorData returns the response's error.data, or nil when it had none.
func (e *ErrSidecarCallFailed) ErrorData() json.RawMessage { return e.Data }
func (e *ErrSidecarCallFailed) ExitCode() int              { return ExitCodeInternalError }
func (e *ErrSidecarCallFailed) ErrorCode() string          { return "sidecar_call_failed" }
