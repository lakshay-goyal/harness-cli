package services

import (
	"path"
	"path/filepath"
	"strings"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// guardReportRenderPaths checks the report file and the output file the user gave, before anything is read.
func guardReportRenderPaths(options ReportRenderOptions) error {
	if options.ReportFileGiven {
		if err := guardGivenReportPath("file", options.ReportFile, reportFileExtension); err != nil {
			return err
		}
	}
	if options.OutputFileGiven {
		if err := guardGivenReportPath("out", options.OutputFile, reportPageExtension); err != nil {
			return err
		}
	}
	return nil
}

// guardGivenReportPath accepts only a relative path with no ".." that ends in the extension.
func guardGivenReportPath(field string, givenPath string, extension string) error {
	if strings.TrimSpace(givenPath) == "" {
		return apperrors.NewErrInvalidInput(field, "must not be blank")
	}
	if filepath.IsAbs(givenPath) || strings.HasPrefix(givenPath, "/") || strings.HasPrefix(givenPath, "\\") {
		return apperrors.NewErrInvalidInput(field, "must be a path inside the project folder, not an absolute path")
	}
	for _, element := range strings.Split(strings.ReplaceAll(givenPath, "\\", "/"), "/") {
		if element == ".." {
			return apperrors.NewErrInvalidInput(field, "must not contain ..")
		}
	}
	if !strings.HasSuffix(givenPath, extension) || path.Base(givenPath) == extension {
		return apperrors.NewErrInvalidInput(field, "must be a file name ending in "+extension)
	}
	return nil
}

// guardReportIsNotNil stops RenderHTML from working on a missing report.
func guardReportIsNotNil(report *models.VerifyReport) error {
	if report == nil {
		return apperrors.NewErrInvalidInput("report", "there is no report to render")
	}
	return nil
}
