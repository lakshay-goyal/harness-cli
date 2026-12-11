package shared

import (
	"context"

	"harness_cli/internal/apperrors/sharederrors"
)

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

// guardInitNotCancelled returns ErrProjectInitCancelled when ctx is done, so nothing is written after Ctrl-C (D61).
func (service *projectService) guardInitNotCancelled(ctx context.Context) error {
	if ctx.Err() != nil {
		service.logger.Error("project init cancelled after the git step", "directory", service.projectDirectory, "error", ctx.Err())
		return sharederrors.NewErrProjectInitCancelled(ctx.Err())
	}
	return nil
}
