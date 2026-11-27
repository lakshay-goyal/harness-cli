// Package mappers converts data between layers using small named functions.
//
// request -> model  (when we create something)
// model   -> DTO    (when we show something)
package mappers

import (
	"time"

	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
	"harness_cli/internal/requests"
)

// displayTimeFormat is how dates are shown to the user.
const displayTimeFormat = "2006-01-02 15:04 MST"

// ToNewProjectState builds a brand-new project state from an init request.
func ToNewProjectState(request requests.InitProjectRequest, createdAt time.Time) *models.ProjectState {
	return &models.ProjectState{
		SchemaVersion: models.CurrentProjectStateSchemaVersion,
		Name:          request.Name,
		Goal:          request.Goal,
		Phase:         models.PhaseIntake,
		CreatedAt:     createdAt,
		UpdatedAt:     createdAt,
	}
}

// ToProjectStatusDTO turns a saved project state into what the user sees.
func ToProjectStatusDTO(state *models.ProjectState) dtos.ProjectStatusDTO {
	return dtos.ProjectStatusDTO{
		Name:      state.Name,
		Goal:      state.Goal,
		Phase:     string(state.Phase),
		CreatedAt: state.CreatedAt.Format(displayTimeFormat),
	}
}
