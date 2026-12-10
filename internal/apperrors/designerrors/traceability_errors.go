package designerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrTraceabilityFileCorrupt means traceability.json is not a JSON object or has no usable schema_version.
type ErrTraceabilityFileCorrupt struct {
	Reason string
	Err    error
}

// NewErrTraceabilityFileCorrupt creates an ErrTraceabilityFileCorrupt.
func NewErrTraceabilityFileCorrupt(reason string, err error) error {
	return &ErrTraceabilityFileCorrupt{Reason: reason, Err: err}
}

func (e *ErrTraceabilityFileCorrupt) Error() string {
	return fmt.Sprintf("traceability.json is corrupt: %s", e.Reason)
}

func (e *ErrTraceabilityFileCorrupt) Unwrap() error     { return e.Err }
func (e *ErrTraceabilityFileCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrTraceabilityFileCorrupt) ErrorCode() string { return "traceability_file_corrupt" }

// ErrUnsupportedTraceabilityVersion means traceability.json was written by a newer forge.
type ErrUnsupportedTraceabilityVersion struct {
	Found     int
	Supported int
}

// NewErrUnsupportedTraceabilityVersion creates an ErrUnsupportedTraceabilityVersion.
func NewErrUnsupportedTraceabilityVersion(found, supported int) error {
	return &ErrUnsupportedTraceabilityVersion{Found: found, Supported: supported}
}

func (e *ErrUnsupportedTraceabilityVersion) Error() string {
	return fmt.Sprintf("traceability.json has schema_version %d; this forge reads version %d", e.Found, e.Supported)
}

func (e *ErrUnsupportedTraceabilityVersion) ExitCode() int { return sharederrors.ExitCodeInternalError }
func (e *ErrUnsupportedTraceabilityVersion) ErrorCode() string {
	return "traceability_version_unsupported"
}

// ErrSavingTraceability wraps a lower-level failure while writing traceability.json.
type ErrSavingTraceability struct {
	Err error
}

// NewErrSavingTraceability creates an ErrSavingTraceability.
func NewErrSavingTraceability(err error) error {
	return &ErrSavingTraceability{Err: err}
}

func (e *ErrSavingTraceability) Error() string {
	return fmt.Sprintf("could not save the traceability matrix: %v", e.Err)
}

func (e *ErrSavingTraceability) Unwrap() error     { return e.Err }
func (e *ErrSavingTraceability) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingTraceability) ErrorCode() string { return "traceability_save_failed" }
