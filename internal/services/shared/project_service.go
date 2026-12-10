package shared

import (
	"log/slog"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
)

// ProjectService creates and reads the Forge project in the current folder.
type ProjectService interface {
	// InitProject creates a new project. The request must already be validated.
	InitProject(request requests.InitProjectRequest) (*sharedmodels.ProjectState, error)
	// GetProjectStatus returns the saved project.
	GetProjectStatus() (*sharedmodels.ProjectState, error)
}

type projectService struct {
	projectRepository sharedrepositories.ProjectRepository
	logger            *slog.Logger
	currentTime       func() time.Time
}

// NewProjectService is the factory for ProjectService. Every dependency is
// passed in, so tests can give it an in-memory repository and a fixed clock.
func NewProjectService(
	projectRepository sharedrepositories.ProjectRepository,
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
func (service *projectService) InitProject(request requests.InitProjectRequest) (*sharedmodels.ProjectState, error) {
	if err := service.guardProjectDoesNotExist(); err != nil {
		return nil, err
	}

	newState := sharedmappers.ToNewProjectState(request, service.currentTime())

	if err := service.projectRepository.SaveProjectState(newState); err != nil {
		service.logger.Error("saving project state failed", "project", request.Name, "error", err)
		return nil, sharederrors.NewErrSavingProject(err)
	}

	service.logger.Info("project initialized", "project", newState.Name)
	return newState, nil
}

// GetProjectStatus loads the project state saved by InitProject.
func (service *projectService) GetProjectStatus() (*sharedmodels.ProjectState, error) {
	if err := service.guardProjectExists(); err != nil {
		return nil, err
	}

	state, err := service.projectRepository.FindProjectState()
	if err != nil {
		service.logger.Error("loading project state failed", "error", err)
		return nil, sharederrors.NewErrLoadingProject(err)
	}

	return state, nil
}
