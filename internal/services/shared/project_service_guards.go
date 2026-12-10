package shared

import "harness_cli/internal/apperrors/sharederrors"

// guardProjectDoesNotExist stops `forge init` from overwriting an existing project.
func (service *projectService) guardProjectDoesNotExist() error {
	exists, err := service.projectRepository.ProjectStateExists()
	if err != nil {
		service.logger.Error("checking for an existing project failed", "error", err)
		return sharederrors.NewErrLoadingProject(err)
	}
	if exists {
		return sharederrors.NewErrProjectAlreadyInitialized(service.projectRepository.StorageLocation())
	}
	return nil
}

// guardProjectExists makes sure there is a project to read.
func (service *projectService) guardProjectExists() error {
	exists, err := service.projectRepository.ProjectStateExists()
	if err != nil {
		service.logger.Error("checking for an existing project failed", "error", err)
		return sharederrors.NewErrLoadingProject(err)
	}
	if !exists {
		return sharederrors.NewErrProjectNotFound(service.projectRepository.StorageLocation())
	}
	return nil
}
