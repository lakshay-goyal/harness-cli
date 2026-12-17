package shared

import (
	"errors"
	"log/slog"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// ChangeStateUnderLock runs a change of state.json while no other Forge process changes it. An error of the change comes
// back as it is. When there is no lock to get, the change does not run and the error is ErrProjectBusy or
// ErrLockingProject.
func ChangeStateUnderLock(stateLock types.LockingFileStore, logger *slog.Logger, change func() error) error {
	var changeError error
	lockError := stateLock.WithLock(func() error {
		changeError = change()
		return nil
	})
	if changeError != nil {
		return changeError
	}
	if lockError == nil {
		return nil
	}
	logger.Error("locking the project failed", "folder", stateLock.RootDirectory(), "error", lockError)
	if errors.Is(lockError, storage.ErrLockTimeout) {
		return sharederrors.NewErrProjectBusy(storage.LockWaitLimit)
	}
	return sharederrors.NewErrLockingProject(stateLock.RootDirectory(), lockError)
}
