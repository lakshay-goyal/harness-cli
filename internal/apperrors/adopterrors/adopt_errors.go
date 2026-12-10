package adopterrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrAdoptSourceNotFound means the file to adopt does not exist in the project folder.
type ErrAdoptSourceNotFound struct {
	Path string
}

// NewErrAdoptSourceNotFound creates an ErrAdoptSourceNotFound.
func NewErrAdoptSourceNotFound(path string) error {
	return &ErrAdoptSourceNotFound{Path: path}
}

func (e *ErrAdoptSourceNotFound) Error() string {
	return fmt.Sprintf("cannot adopt %s: the file does not exist in the project folder", e.Path)
}

func (e *ErrAdoptSourceNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrAdoptSourceNotFound) ErrorCode() string { return "adopt_source_not_found" }

// ErrAdoptSourceTooLarge means the file to adopt is bigger than adopt reads.
type ErrAdoptSourceTooLarge struct {
	Path  string
	Size  int64
	Limit int64
}

// NewErrAdoptSourceTooLarge creates an ErrAdoptSourceTooLarge.
func NewErrAdoptSourceTooLarge(path string, size int64, limit int64) error {
	return &ErrAdoptSourceTooLarge{Path: path, Size: size, Limit: limit}
}

func (e *ErrAdoptSourceTooLarge) Error() string {
	return fmt.Sprintf("%s is %d bytes; adopt reads at most %d", e.Path, e.Size, e.Limit)
}

func (e *ErrAdoptSourceTooLarge) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrAdoptSourceTooLarge) ErrorCode() string { return "adopt_source_too_large" }

// ErrAdoptUnsupportedSource means adopt cannot tell from the file extension what kind of file it is.
type ErrAdoptUnsupportedSource struct {
	Path      string
	Extension string
}

// NewErrAdoptUnsupportedSource creates an ErrAdoptUnsupportedSource.
func NewErrAdoptUnsupportedSource(path string, extension string) error {
	return &ErrAdoptUnsupportedSource{Path: path, Extension: extension}
}

func (e *ErrAdoptUnsupportedSource) Error() string {
	return fmt.Sprintf("cannot tell what %s is (%s); use --kind n8n or --kind script", e.Path, e.Extension)
}

func (e *ErrAdoptUnsupportedSource) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrAdoptUnsupportedSource) ErrorCode() string { return "adopt_source_unsupported" }

// ErrAdoptSourceInvalid means the file is not an n8n workflow export.
type ErrAdoptSourceInvalid struct {
	Path   string
	Reason string
}

// NewErrAdoptSourceInvalid creates an ErrAdoptSourceInvalid.
func NewErrAdoptSourceInvalid(path string, reason string) error {
	return &ErrAdoptSourceInvalid{Path: path, Reason: reason}
}

func (e *ErrAdoptSourceInvalid) Error() string {
	return fmt.Sprintf("%s is not an n8n workflow export: %s", e.Path, e.Reason)
}

func (e *ErrAdoptSourceInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrAdoptSourceInvalid) ErrorCode() string { return "adopt_source_invalid" }

// ErrAdoptWouldOverwrite means adopt would replace a file that already exists.
type ErrAdoptWouldOverwrite struct {
	Path string
}

// NewErrAdoptWouldOverwrite creates an ErrAdoptWouldOverwrite.
func NewErrAdoptWouldOverwrite(path string) error {
	return &ErrAdoptWouldOverwrite{Path: path}
}

func (e *ErrAdoptWouldOverwrite) Error() string {
	return fmt.Sprintf("adopt would overwrite %s; adopt only into a new project", e.Path)
}

func (e *ErrAdoptWouldOverwrite) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrAdoptWouldOverwrite) ErrorCode() string { return "adopt_would_overwrite" }

// ErrAdoptInferenceFailed means the architect could not give a usable spec for a script, even after one repair.
type ErrAdoptInferenceFailed struct {
	Problems []string
}

// NewErrAdoptInferenceFailed creates an ErrAdoptInferenceFailed.
func NewErrAdoptInferenceFailed(problems []string) error {
	return &ErrAdoptInferenceFailed{Problems: problems}
}

func (e *ErrAdoptInferenceFailed) Error() string {
	return "could not infer a spec from the script: " + strings.Join(e.Problems, "; ")
}

func (e *ErrAdoptInferenceFailed) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrAdoptInferenceFailed) ErrorCode() string { return "adopt_inference_failed" }

// ErrAdoptedSpecInvalid means the spec built from the source breaks a spec rule.
type ErrAdoptedSpecInvalid struct {
	Problems []string
}

// NewErrAdoptedSpecInvalid creates an ErrAdoptedSpecInvalid.
func NewErrAdoptedSpecInvalid(problems []string) error {
	return &ErrAdoptedSpecInvalid{Problems: problems}
}

func (e *ErrAdoptedSpecInvalid) Error() string {
	return "the adopted spec is not valid: " + strings.Join(e.Problems, "; ")
}

func (e *ErrAdoptedSpecInvalid) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrAdoptedSpecInvalid) ErrorCode() string { return "adopted_spec_invalid" }

// ErrAdoptedIntentInvalid means the intent built from the source breaks an intent rule.
type ErrAdoptedIntentInvalid struct {
	Problems []string
}

// NewErrAdoptedIntentInvalid creates an ErrAdoptedIntentInvalid.
func NewErrAdoptedIntentInvalid(problems []string) error {
	return &ErrAdoptedIntentInvalid{Problems: problems}
}

func (e *ErrAdoptedIntentInvalid) Error() string {
	return "the adopted intent is not valid: " + strings.Join(e.Problems, "; ")
}

func (e *ErrAdoptedIntentInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrAdoptedIntentInvalid) ErrorCode() string { return "adopted_intent_invalid" }

// ErrLoadingAdoptSource wraps a lower-level failure while reading the file to adopt.
type ErrLoadingAdoptSource struct {
	Path string
	Err  error
}

// NewErrLoadingAdoptSource creates an ErrLoadingAdoptSource.
func NewErrLoadingAdoptSource(path string, err error) error {
	return &ErrLoadingAdoptSource{Path: path, Err: err}
}

func (e *ErrLoadingAdoptSource) Error() string {
	return fmt.Sprintf("could not read %s: %v", e.Path, e.Err)
}

func (e *ErrLoadingAdoptSource) Unwrap() error     { return e.Err }
func (e *ErrLoadingAdoptSource) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingAdoptSource) ErrorCode() string { return "adopt_source_load_failed" }

// ErrCheckingAdoptTarget wraps a lower-level failure while checking whether a file adopt will write already exists.
type ErrCheckingAdoptTarget struct {
	Path string
	Err  error
}

// NewErrCheckingAdoptTarget creates an ErrCheckingAdoptTarget.
func NewErrCheckingAdoptTarget(path string, err error) error {
	return &ErrCheckingAdoptTarget{Path: path, Err: err}
}

func (e *ErrCheckingAdoptTarget) Error() string {
	return fmt.Sprintf("could not check whether %s already exists: %v", e.Path, e.Err)
}

func (e *ErrCheckingAdoptTarget) Unwrap() error     { return e.Err }
func (e *ErrCheckingAdoptTarget) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrCheckingAdoptTarget) ErrorCode() string { return "adopt_target_check_failed" }

// ErrSavingAdoption wraps a lower-level failure while saving the adopted files.
type ErrSavingAdoption struct {
	Path string
	Err  error
}

// NewErrSavingAdoption creates an ErrSavingAdoption.
func NewErrSavingAdoption(path string, err error) error {
	return &ErrSavingAdoption{Path: path, Err: err}
}

func (e *ErrSavingAdoption) Error() string {
	return fmt.Sprintf("could not save %s: %v; nothing was kept", e.Path, e.Err)
}

func (e *ErrSavingAdoption) Unwrap() error     { return e.Err }
func (e *ErrSavingAdoption) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingAdoption) ErrorCode() string { return "adopt_save_failed" }

// ErrAdoptCancelled means the user (or a deadline) stopped adopt before it saved anything.
type ErrAdoptCancelled struct {
	Err error
}

// NewErrAdoptCancelled creates an ErrAdoptCancelled.
func NewErrAdoptCancelled(err error) error {
	return &ErrAdoptCancelled{Err: err}
}

func (e *ErrAdoptCancelled) Error() string {
	return fmt.Sprintf("adopt cancelled: %v; nothing was written", e.Err)
}

func (e *ErrAdoptCancelled) Unwrap() error     { return e.Err }
func (e *ErrAdoptCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrAdoptCancelled) ErrorCode() string { return "adopt_cancelled" }

// ErrAdoptMisconfigured means adopt was built without one of its dependencies.
type ErrAdoptMisconfigured struct {
	Dependency string
}

// NewErrAdoptMisconfigured creates an ErrAdoptMisconfigured.
func NewErrAdoptMisconfigured(dependency string) error {
	return &ErrAdoptMisconfigured{Dependency: dependency}
}

func (e *ErrAdoptMisconfigured) Error() string {
	return fmt.Sprintf("adopt is not wired: %s is missing", e.Dependency)
}

func (e *ErrAdoptMisconfigured) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrAdoptMisconfigured) ErrorCode() string { return "adopt_misconfigured" }
