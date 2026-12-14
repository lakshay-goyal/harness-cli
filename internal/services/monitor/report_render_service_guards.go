package monitor

import (
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// guardReportRenderPaths checks the report file and the output file the user gave, before anything is read.
func guardReportRenderPaths(options types.ReportRenderOptions) error {
	if options.ReportFileGiven {
		if err := shared.GuardGivenReportPath("file", options.ReportFile, reportFileExtension); err != nil {
			return err
		}
	}
	if options.OutputFileGiven {
		if err := shared.GuardGivenReportPath("out", options.OutputFile, reportPageExtension); err != nil {
			return err
		}
	}
	return nil
}

// guardReportIsNotNil stops RenderHTML from working on a missing report.
func guardReportIsNotNil(report *verifymodels.VerifyReport) error {
	if report == nil {
		return sharederrors.NewErrInvalidInput("report", "there is no report to render")
	}
	return nil
}
