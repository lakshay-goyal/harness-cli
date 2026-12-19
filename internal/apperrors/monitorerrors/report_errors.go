package monitorerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrReportNotFound means no verification report was saved yet.
type ErrReportNotFound struct {
	Directory string
}

// NewErrReportNotFound creates an ErrReportNotFound.
func NewErrReportNotFound(directory string) error {
	return &ErrReportNotFound{Directory: directory}
}

func (e *ErrReportNotFound) Error() string {
	return fmt.Sprintf("no verification report found in %s; run the verify first (run_verify)", e.Directory)
}

func (e *ErrReportNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrReportNotFound) ErrorCode() string { return "report_not_found" }

// ErrSavingReport wraps a lower-level failure while writing a verification report.
type ErrSavingReport struct {
	Err error
}

// NewErrSavingReport creates an ErrSavingReport.
func NewErrSavingReport(err error) error {
	return &ErrSavingReport{Err: err}
}

func (e *ErrSavingReport) Error() string {
	return fmt.Sprintf("could not save the verification report: %v", e.Err)
}

func (e *ErrSavingReport) Unwrap() error     { return e.Err }
func (e *ErrSavingReport) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingReport) ErrorCode() string { return "report_save_failed" }

// ErrLoadingReport wraps a lower-level failure while reading one verification report.
type ErrLoadingReport struct {
	Path string
	Err  error
}

// NewErrLoadingReport creates an ErrLoadingReport.
func NewErrLoadingReport(path string, err error) error {
	return &ErrLoadingReport{Path: path, Err: err}
}

func (e *ErrLoadingReport) Error() string {
	return fmt.Sprintf("could not load the verification report %s: %v", e.Path, e.Err)
}

func (e *ErrLoadingReport) Unwrap() error     { return e.Err }
func (e *ErrLoadingReport) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingReport) ErrorCode() string { return "report_load_failed" }

// ErrUnsupportedReportVersion means a saved report has a schema_version this forge cannot read.
type ErrUnsupportedReportVersion struct {
	Path      string
	Found     int
	Supported int
}

// NewErrUnsupportedReportVersion creates an ErrUnsupportedReportVersion.
func NewErrUnsupportedReportVersion(path string, found int, supported int) error {
	return &ErrUnsupportedReportVersion{Path: path, Found: found, Supported: supported}
}

func (e *ErrUnsupportedReportVersion) Error() string {
	return fmt.Sprintf("verification report %s has schema_version %d; this forge reads version %d", e.Path, e.Found, e.Supported)
}

func (e *ErrUnsupportedReportVersion) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUnsupportedReportVersion) ErrorCode() string { return "report_version_unsupported" }
