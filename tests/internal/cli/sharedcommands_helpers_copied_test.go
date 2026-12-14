package cli_test

import (
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Test helpers copied from the sharedcommands package tests, because a test can only use helpers of its own package.

// newTestProjectService builds a real project service on top of the given store.
func newTestProjectService(fileStore types.FileStore) types.ProjectService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	forgeIndexService := shared.NewForgeIndexService(
		sharedrepositories.NewForgeIndexRepository(storage.NewMemoryFileStore()), types.ForgeIndexSettings{}, testutil.DiscardLogger())
	return shared.NewProjectService(projectRepository, forgeIndexService, &testutil.FakeGitRunner{InsideRepository: true},
		"/test/project", testutil.DiscardLogger(), testutil.FixedClock())
}
