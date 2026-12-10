package monitorerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrRenderingReport means the verification report page could not be built from its template.
type ErrRenderingReport struct {
	Err error
}

// NewErrRenderingReport creates an ErrRenderingReport.
func NewErrRenderingReport(err error) error {
	return &ErrRenderingReport{Err: err}
}

func (e *ErrRenderingReport) Error() string {
	return fmt.Sprintf("could not render the verification report page: %v", e.Err)
}

func (e *ErrRenderingReport) Unwrap() error     { return e.Err }
func (e *ErrRenderingReport) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrRenderingReport) ErrorCode() string { return "report_render_failed" }

// ErrSavingReportPage wraps a lower-level failure while writing the HTML report page.
type ErrSavingReportPage struct {
	Path string
	Err  error
}

// NewErrSavingReportPage creates an ErrSavingReportPage.
func NewErrSavingReportPage(path string, err error) error {
	return &ErrSavingReportPage{Path: path, Err: err}
}

func (e *ErrSavingReportPage) Error() string {
	return fmt.Sprintf("could not save the report page %s: %v", e.Path, e.Err)
}

func (e *ErrSavingReportPage) Unwrap() error     { return e.Err }
func (e *ErrSavingReportPage) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingReportPage) ErrorCode() string { return "report_page_save_failed" }
