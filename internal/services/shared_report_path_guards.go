package services

import (
	"path"
	"path/filepath"
	"strings"

	"harness_cli/internal/apperrors"
)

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
