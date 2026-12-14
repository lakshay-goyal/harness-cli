package research_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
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

// File names the phase service reads and writes inside the forge folder.
const (
	testStateFileName = "state.json"
	testAuditFileName = "audit.jsonl"
)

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

// isJSONFalse reports whether a decoded JSON value is the boolean false.
func isJSONFalse(value any) bool {
	flag, isBool := value.(bool)
	return isBool && !flag
}

// requireExitCode checks the exit code the CLI would use for err.
func requireExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()

	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (error: %v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// requireInvalidInputField fails unless err is an ErrInvalidInput for the field, with exit code 2.
func requireInvalidInputField(t *testing.T, err error, field string) *sharederrors.ErrInvalidInput {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput for %q, got %v", field, err)
	}
	if invalidInputError.Field != field {
		t.Errorf("expected field %q, got %q", field, invalidInputError.Field)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	return invalidInputError
}

// loadStoredState reads state.json back through a fresh repository.
func loadStoredState(t *testing.T, fileStore types.FileStore) *sharedmodels.ProjectState {
	t.Helper()

	state, err := sharedrepositories.NewProjectRepository(fileStore).FindProjectState()
	requireNoError(t, err, "loading the stored state")
	return state
}

// readStoredBytes returns the raw bytes of a stored file, or nil when it does not exist.
func readStoredBytes(t *testing.T, fileStore types.FileStore, fileName string) []byte {
	t.Helper()

	data, err := fileStore.ReadFile(fileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	requireNoError(t, err, "reading "+fileName)
	return data
}

// requireStoredBytesUnchanged fails when a stored file differs from what it was before the action.
func requireStoredBytesUnchanged(t *testing.T, fileStore types.FileStore, fileName string, before []byte) {
	t.Helper()

	if after := readStoredBytes(t, fileStore, fileName); !bytes.Equal(after, before) {
		t.Errorf("expected %s unchanged, it changed from\n%s\nto\n%s", fileName, before, after)
	}
}

// listStoredAudit reads audit.jsonl back through a fresh repository.
func listStoredAudit(t *testing.T, fileStore types.FileStore) []sharedmodels.AuditEntry {
	t.Helper()

	entries, err := sharedrepositories.NewAuditRepository(fileStore).FindAuditEntries()
	requireNoError(t, err, "reading the audit log")
	return entries
}

// sameAuditEntry compares two audit entries field by field, with times compared as instants.
func sameAuditEntry(got sharedmodels.AuditEntry, want sharedmodels.AuditEntry) bool {
	if !got.At.Equal(want.At) {
		return false
	}
	return got.SchemaVersion == want.SchemaVersion && got.Kind == want.Kind && got.Subject == want.Subject &&
		got.Detail == want.Detail && got.By == want.By
}

// newTestProjectService builds a real service on top of any FileStore.
func newTestProjectService(fileStore types.FileStore) types.ProjectService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	forgeIndexService := shared.NewForgeIndexService(
		sharedrepositories.NewForgeIndexRepository(storage.NewMemoryFileStore()), types.ForgeIndexSettings{}, testutil.DiscardLogger())
	return shared.NewProjectService(projectRepository, forgeIndexService, &testutil.FakeGitRunner{InsideRepository: true},
		"/test/project", testutil.DiscardLogger(), testutil.FixedClock())
}
