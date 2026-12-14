package deploy_test

import (
	"context"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Test helpers copied from the shared package tests, because a test can only use helpers of its own package.

// newTestPhaseService builds a real phase service on top of any FileStore.
func newTestPhaseService(fileStore types.FileStore, currentTime func() time.Time) types.PhaseService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	auditRepository := sharedrepositories.NewAuditRepository(fileStore)
	return shared.NewPhaseService(projectRepository, auditRepository, testutil.DiscardLogger(), currentTime)
}

// newInitializedStore returns a memory store that holds a project made by `forge init`.
func newInitializedStore(t *testing.T) *storage.MemoryFileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	_, err := newTestProjectService(fileStore).InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"})
	if err != nil {
		t.Fatalf("init failed: %v", err)
	}
	return fileStore
}

// testClock is a clock the test moves forward by hand.
type testClock struct {
	now time.Time
}

// newTestClock starts a clock at testutil.FixedTime.
func newTestClock() *testClock {
	return &testClock{now: testutil.FixedTime}
}

func (clock *testClock) currentTime() time.Time {
	return clock.now
}

func (clock *testClock) advance(duration time.Duration) {
	clock.now = clock.now.Add(duration)
}

// requireExitCode checks the exit code the CLI would use for err.
func requireExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()

	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (error: %v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// newTestProjectService builds a real service on top of any FileStore.
func newTestProjectService(fileStore types.FileStore) types.ProjectService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	forgeIndexService := shared.NewForgeIndexService(
		sharedrepositories.NewForgeIndexRepository(storage.NewMemoryFileStore()), types.ForgeIndexSettings{}, testutil.DiscardLogger())
	return shared.NewProjectService(projectRepository, forgeIndexService, &testutil.FakeGitRunner{InsideRepository: true},
		"/test/project", testutil.DiscardLogger(), testutil.FixedClock())
}
