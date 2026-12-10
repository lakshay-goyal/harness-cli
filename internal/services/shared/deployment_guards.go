package shared

import (
	"errors"
	"io/fs"
	"log/slog"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/repositories/deployrepositories"
)

// LoadingDeployFilesError logs a failed read of a deploy file and wraps it in ErrLoadingDeployment. Typed Forge
// errors (a corrupt file, a newer version) come back unchanged.
func LoadingDeployFilesError(logger *slog.Logger, err error) error {
	var typedError sharederrors.ExitCoder
	if errors.As(err, &typedError) {
		return err
	}
	logger.Error("reading a deploy file failed", "error", err)
	return deployerrors.NewErrLoadingDeployment(err)
}

// GuardNoActiveDeployment refuses an action that would rewrite the project's node files while a deployment is canary
// or live: scheduled runs execute those files, and the live version is never edited in place (PRD; branch review B02).
// No deployment.json, or an undeployed one, passes. Build and the fix loop call it; forge update works in a workspace.
func GuardNoActiveDeployment(deploymentRepository deployrepositories.DeploymentRepository, logger *slog.Logger, action string) error {
	deployment, err := deploymentRepository.FindDeployment()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return LoadingDeployFilesError(logger, err)
	}
	if deployment.Status == deploymodels.DeploymentStatusUndeployed {
		return nil
	}
	logger.Error("refused to change a deployed workflow in place", "action", action, "status", deployment.Status)
	return deployerrors.NewErrDeployedWorkflowImmutable(action, deployment.EntryID, deployment.Status)
}
