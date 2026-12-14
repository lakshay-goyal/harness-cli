package bench_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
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

// requireNoError stops the test when a setup or action step failed.
func requireNoError(t *testing.T, err error, action string) {
	t.Helper()

	if err != nil {
		t.Fatalf("%s failed: %v", action, err)
	}
}

// requireMarshalJSON encodes a test value as JSON and stops the test when that fails.
func requireMarshalJSON(t *testing.T, value any) []byte {
	t.Helper()

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	return encoded
}

// requireExitCode checks the exit code the CLI would use for err.
func requireExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()

	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (error: %v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// loadStoredState reads state.json back through a fresh repository.
func loadStoredState(t *testing.T, fileStore types.FileStore) *sharedmodels.ProjectState {
	t.Helper()

	state, err := sharedrepositories.NewProjectRepository(fileStore).FindProjectState()
	requireNoError(t, err, "loading the stored state")
	return state
}

// listStoredAudit reads audit.jsonl back through a fresh repository.
func listStoredAudit(t *testing.T, fileStore types.FileStore) []sharedmodels.AuditEntry {
	t.Helper()

	entries, err := sharedrepositories.NewAuditRepository(fileStore).FindAuditEntries()
	requireNoError(t, err, "reading the audit log")
	return entries
}

// newTestProjectService builds a real service on top of any FileStore.
func newTestProjectService(fileStore types.FileStore) types.ProjectService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	forgeIndexService := shared.NewForgeIndexService(
		sharedrepositories.NewForgeIndexRepository(storage.NewMemoryFileStore()), types.ForgeIndexSettings{}, testutil.DiscardLogger())
	return shared.NewProjectService(projectRepository, forgeIndexService, &testutil.FakeGitRunner{InsideRepository: true},
		"/test/project", testutil.DiscardLogger(), testutil.FixedClock())
}
