package requests

import (
	"path/filepath"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/validators"
)

// northStarFieldName is the field name used in every error of this request.
const northStarFieldName = "project-dir"

// NorthStarRequest is the input of `forge metrics north-star`.
type NorthStarRequest struct {
	ProjectDirectories []string // already defaulted by the command
	JSON               bool
}

// Validate checks that there is at least one folder, that none is blank and that no folder is named twice.
func (request NorthStarRequest) Validate() error {
	if len(request.ProjectDirectories) == 0 {
		return sharederrors.NewErrInvalidInput(northStarFieldName, "give at least one project folder")
	}
	alreadySeen := map[string]bool{}
	for _, directory := range request.ProjectDirectories {
		if err := validators.RequireNotBlank(northStarFieldName, directory); err != nil {
			return err
		}
		cleanedDirectory := filepath.Clean(directory)
		if alreadySeen[cleanedDirectory] {
			return sharederrors.NewErrInvalidInput(northStarFieldName, "the folder "+cleanedDirectory+" is given twice")
		}
		alreadySeen[cleanedDirectory] = true
	}
	return nil
}
