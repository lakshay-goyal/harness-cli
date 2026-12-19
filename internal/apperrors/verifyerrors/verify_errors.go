package verifyerrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrVerificationFailed means a verify layer ran and failed (verdict fail).
type ErrVerificationFailed struct {
	ReportPath string
	Layers     []string
}

// NewErrVerificationFailed creates an ErrVerificationFailed.
func NewErrVerificationFailed(reportPath string, layers []string) error {
	return &ErrVerificationFailed{ReportPath: reportPath, Layers: layers}
}

func (e *ErrVerificationFailed) Error() string {
	return fmt.Sprintf("verification failed in %s (report: %s)", strings.Join(e.Layers, ", "), e.ReportPath)
}

func (e *ErrVerificationFailed) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrVerificationFailed) ErrorCode() string { return "verification_failed" }

// ErrVerificationBlocked means a mandatory verify layer has no passing evidence (verdict blocked).
type ErrVerificationBlocked struct {
	ReportPath string
	Layers     []string
}

// NewErrVerificationBlocked creates an ErrVerificationBlocked.
func NewErrVerificationBlocked(reportPath string, layers []string) error {
	return &ErrVerificationBlocked{ReportPath: reportPath, Layers: layers}
}

func (e *ErrVerificationBlocked) Error() string {
	return fmt.Sprintf("verification is blocked: %s has no passing evidence (report: %s)", strings.Join(e.Layers, ", "), e.ReportPath)
}

func (e *ErrVerificationBlocked) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrVerificationBlocked) ErrorCode() string { return "verification_blocked" }

// ErrVerificationInfrastructure means a mandatory verify layer hit an infrastructure error (verdict error).
type ErrVerificationInfrastructure struct {
	ReportPath string
	Layers     []string
}

// NewErrVerificationInfrastructure creates an ErrVerificationInfrastructure.
func NewErrVerificationInfrastructure(reportPath string, layers []string) error {
	return &ErrVerificationInfrastructure{ReportPath: reportPath, Layers: layers}
}

func (e *ErrVerificationInfrastructure) Error() string {
	return fmt.Sprintf("verification could not finish: infrastructure error in %s (report: %s); retry", strings.Join(e.Layers, ", "), e.ReportPath)
}

func (e *ErrVerificationInfrastructure) ExitCode() int {
	return sharederrors.ExitCodeDependencyUnavailable
}
func (e *ErrVerificationInfrastructure) ErrorCode() string { return "verification_infra_error" }

// ErrVerificationCancelled means the verify run was cancelled before it could save a report.
type ErrVerificationCancelled struct {
	Err error
}

// NewErrVerificationCancelled creates an ErrVerificationCancelled.
func NewErrVerificationCancelled(err error) error {
	return &ErrVerificationCancelled{Err: err}
}

func (e *ErrVerificationCancelled) Error() string {
	return fmt.Sprintf("verification cancelled: %v", e.Err)
}

func (e *ErrVerificationCancelled) Unwrap() error     { return e.Err }
func (e *ErrVerificationCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrVerificationCancelled) ErrorCode() string { return "verification_cancelled" }

// ErrVerifyInputMissing means a file verify needs (intent.yaml) does not exist yet.
type ErrVerifyInputMissing struct {
	Artifact string
}

// NewErrVerifyInputMissing creates an ErrVerifyInputMissing.
func NewErrVerifyInputMissing(artifact string) error {
	return &ErrVerifyInputMissing{Artifact: artifact}
}

func (e *ErrVerifyInputMissing) Error() string {
	return fmt.Sprintf("no %s found; tell Forge your goal in the chat first (start_project)", e.Artifact)
}

func (e *ErrVerifyInputMissing) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrVerifyInputMissing) ErrorCode() string { return "verify_input_missing" }

// ErrVerifyMisconfigured means the verify service was built without a dependency it needs.
type ErrVerifyMisconfigured struct {
	Dependency string
}

// NewErrVerifyMisconfigured creates an ErrVerifyMisconfigured.
func NewErrVerifyMisconfigured(dependency string) error {
	return &ErrVerifyMisconfigured{Dependency: dependency}
}

func (e *ErrVerifyMisconfigured) Error() string {
	return fmt.Sprintf("verify is not wired: %s is missing", e.Dependency)
}

func (e *ErrVerifyMisconfigured) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrVerifyMisconfigured) ErrorCode() string { return "verify_misconfigured" }

// ErrWritingVerifyHTML wraps a failure while writing the HTML page of a saved verify report.
type ErrWritingVerifyHTML struct {
	ReportPath string
	Err        error
}

// NewErrWritingVerifyHTML creates an ErrWritingVerifyHTML.
func NewErrWritingVerifyHTML(reportPath string, err error) error {
	return &ErrWritingVerifyHTML{ReportPath: reportPath, Err: err}
}

func (e *ErrWritingVerifyHTML) Error() string {
	return fmt.Sprintf("could not write the HTML page for %s: %v", e.ReportPath, e.Err)
}

func (e *ErrWritingVerifyHTML) Unwrap() error     { return e.Err }
func (e *ErrWritingVerifyHTML) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrWritingVerifyHTML) ErrorCode() string { return "verify_html_write_failed" }
