package cli

import (
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Test helpers copied from the sharedcommands package tests, because a test can only use helpers of its own package.

// newTestProjectService builds a real project service on top of the given store.
func newTestProjectService(fileStore storage.FileStore) shared.ProjectService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	return shared.NewProjectService(projectRepository, testutil.DiscardLogger(), testutil.FixedClock())
}
