package monitorrepositories_test

import (
	"errors"
	"os"
	"syscall"
	"testing"

	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// folderDeletingFaultyStore returns deleteError from DeleteFolder.
type folderDeletingFaultyStore struct {
	*storage.MemoryFileStore
	deleteError error
}

func (store folderDeletingFaultyStore) DeleteFolder(string) error {
	return store.deleteError
}

// V5: a killed installer that still writes into the environment makes DeleteFolder fail with directory not empty;
// the workspace cleanup treats that as harmless left-behind files and succeeds.
func TestUpdateWorkspaceCleanupAcceptsDirectoryNotEmpty(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	forgeStore := folderDeletingFaultyStore{MemoryFileStore: memoryStore,
		deleteError: &os.PathError{Op: "remove", Path: "exports", Err: syscall.ENOTEMPTY}}
	repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, memoryStore)
	workspace := monitormodels.UpdateWorkspace{Name: "candidate",
		ForgeDirectory: "updates/current/candidate/project/.forge", ProjectDirectory: "updates/current/candidate/project", Files: []string{}}

	if err := repository.DeleteWorkspace(workspace); err != nil {
		t.Errorf("err = %v, want nil for files a still-writing installer leaves behind", err)
	}
}

// V2: any other cleanup failure is returned so the service can say the files stay.
func TestUpdateWorkspaceCleanupReturnsOtherErrors(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	forgeStore := folderDeletingFaultyStore{MemoryFileStore: memoryStore, deleteError: storage.ErrNotInsideStore}
	repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, memoryStore)
	workspace := monitormodels.UpdateWorkspace{Name: "candidate",
		ForgeDirectory: "updates/current/candidate/project/.forge", ProjectDirectory: "updates/current/candidate/project", Files: []string{}}

	err := repository.DeleteWorkspace(workspace)

	if !errors.Is(err, storage.ErrNotInsideStore) {
		t.Errorf("err = %v, want ErrNotInsideStore", err)
	}
	var _ types.UpdateWorkspaceRepository = repository
}
