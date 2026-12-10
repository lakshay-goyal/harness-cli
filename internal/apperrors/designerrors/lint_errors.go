package designerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// noLintInputReturned stands in for the cause when a repository returned nothing and no error.
const noLintInputReturned = "no data returned"

// ErrLintFailed means lint ran and found at least one error finding.
type ErrLintFailed struct {
	SpecPath   string
	ErrorCount int
}

// NewErrLintFailed creates an ErrLintFailed.
func NewErrLintFailed(specPath string, errorCount int) error {
	return &ErrLintFailed{SpecPath: specPath, ErrorCount: errorCount}
}

func (e *ErrLintFailed) Error() string {
	if e.ErrorCount == 1 {
		return fmt.Sprintf("lint found 1 error in %s", e.SpecPath)
	}
	return fmt.Sprintf("lint found %d errors in %s", e.ErrorCount, e.SpecPath)
}

func (e *ErrLintFailed) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrLintFailed) ErrorCode() string { return "lint_failed" }

// ErrLintSpecNotFound means there is no workflow spec file at the path lint was asked to check.
type ErrLintSpecNotFound struct {
	SpecPath string
}

// NewErrLintSpecNotFound creates an ErrLintSpecNotFound.
func NewErrLintSpecNotFound(specPath string) error {
	return &ErrLintSpecNotFound{SpecPath: specPath}
}

func (e *ErrLintSpecNotFound) Error() string {
	return fmt.Sprintf("no workflow spec at %s", e.SpecPath)
}

func (e *ErrLintSpecNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrLintSpecNotFound) ErrorCode() string { return "lint_spec_not_found" }

// ErrLintInputMalformed means a file lint reads (the spec or intent.yaml) is not a valid document.
type ErrLintInputMalformed struct {
	Artifact string
	Cause    error
}

// NewErrLintInputMalformed creates an ErrLintInputMalformed.
func NewErrLintInputMalformed(artifact string, cause error) error {
	return &ErrLintInputMalformed{Artifact: artifact, Cause: cause}
}

func (e *ErrLintInputMalformed) Error() string {
	return fmt.Sprintf("cannot lint: %s is malformed: %v", e.Artifact, e.Cause)
}

func (e *ErrLintInputMalformed) Unwrap() error     { return e.Cause }
func (e *ErrLintInputMalformed) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrLintInputMalformed) ErrorCode() string { return "lint_input_malformed" }

// ErrLoadingLintInput wraps a lower-level failure while reading a file lint needs.
// Cause is nil when the repository returned nothing and no error.
type ErrLoadingLintInput struct {
	Artifact string
	Cause    error
}

// NewErrLoadingLintInput creates an ErrLoadingLintInput.
func NewErrLoadingLintInput(artifact string, cause error) error {
	return &ErrLoadingLintInput{Artifact: artifact, Cause: cause}
}

func (e *ErrLoadingLintInput) Error() string {
	if e.Cause == nil {
		return fmt.Sprintf("cannot lint: loading %s failed: %s", e.Artifact, noLintInputReturned)
	}
	return fmt.Sprintf("cannot lint: loading %s failed: %v", e.Artifact, e.Cause)
}

func (e *ErrLoadingLintInput) Unwrap() error     { return e.Cause }
func (e *ErrLoadingLintInput) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingLintInput) ErrorCode() string { return "loading_lint_input_failed" }

// ErrLintRulesMisconfigured means the lint service was built with no rules or with a rule id twice.
type ErrLintRulesMisconfigured struct {
	Reason string
}

// NewErrLintRulesMisconfigured creates an ErrLintRulesMisconfigured.
func NewErrLintRulesMisconfigured(reason string) error {
	return &ErrLintRulesMisconfigured{Reason: reason}
}

func (e *ErrLintRulesMisconfigured) Error() string {
	return fmt.Sprintf("lint is misconfigured: %s", e.Reason)
}

func (e *ErrLintRulesMisconfigured) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLintRulesMisconfigured) ErrorCode() string { return "lint_rules_misconfigured" }
