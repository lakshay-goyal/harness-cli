// Package services holds the business logic of Forge.
//
// A service makes decisions: it runs the business guards, calls the
// repositories, logs what happened and returns typed errors from apperrors.
// It never parses flags and never prints to the terminal.
//
// Each domain is split into small files so the happy path stays easy to read:
//   - project_service.go        the interface, constructor and main methods
//   - project_service_guards.go the business rules ("guards")
package services

import (
	"log/slog"
	"time"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/mappers"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories"
	"harness_cli/internal/requests"
)

// ProjectService creates and reads the Forge project in the current folder.
type ProjectService interface {
	// InitProject creates a new project. The request must already be validated.
	InitProject(request requests.InitProjectRequest) (*models.ProjectState, error)
	// GetProjectStatus returns the saved project.
	GetProjectStatus() (*models.ProjectState, error)
}

type projectService struct {
	projectRepository repositories.ProjectRepository
	logger            *slog.Logger
	currentTime       func() time.Time
}

// NewProjectService is the factory for ProjectService. Every dependency is
// passed in, so tests can give it an in-memory repository and a fixed clock.
func NewProjectService(
	projectRepository repositories.ProjectRepository,
	logger *slog.Logger,
	currentTime func() time.Time,
) ProjectService {
	return &projectService{
		projectRepository: projectRepository,
		logger:            logger,
		currentTime:       currentTime,
	}
}

// InitProject creates and saves a new project state in the intake phase.
func (service *projectService) InitProject(request requests.InitProjectRequest) (*models.ProjectState, error) {
	if err := service.guardProjectDoesNotExist(); err != nil {
		return nil, err
	}

	newState := mappers.ToNewProjectState(request, service.currentTime())

	if err := service.projectRepository.SaveProjectState(newState); err != nil {
		service.logger.Error("saving project state failed", "project", request.Name, "error", err)
		return nil, apperrors.NewErrSavingProject(err)
	}

	service.logger.Info("project initialized", "project", newState.Name)
	return newState, nil
}

// GetProjectStatus loads the project state saved by InitProject.
func (service *projectService) GetProjectStatus() (*models.ProjectState, error) {
	if err := service.guardProjectExists(); err != nil {
		return nil, err
	}

	state, err := service.projectRepository.FindProjectState()
	if err != nil {
		service.logger.Error("loading project state failed", "error", err)
		return nil, apperrors.NewErrLoadingProject(err)
	}

	return state, nil
}
