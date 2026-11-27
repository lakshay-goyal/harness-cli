package services

import "harness_cli/internal/apperrors"

// guardProjectDoesNotExist stops `forge init` from overwriting an existing project.
func (service *projectService) guardProjectDoesNotExist() error {
	exists, err := service.projectRepository.ProjectStateExists()
	if err != nil {
		service.logger.Error("checking for an existing project failed", "error", err)
		return apperrors.NewErrLoadingProject(err)
	}
	if exists {
		return apperrors.NewErrProjectAlreadyInitialized(service.projectRepository.StorageLocation())
	}
	return nil
}

// guardProjectExists makes sure there is a project to read.
func (service *projectService) guardProjectExists() error {
	exists, err := service.projectRepository.ProjectStateExists()
	if err != nil {
		service.logger.Error("checking for an existing project failed", "error", err)
		return apperrors.NewErrLoadingProject(err)
	}
	if !exists {
		return apperrors.NewErrProjectNotFound(service.projectRepository.StorageLocation())
	}
	return nil
}
