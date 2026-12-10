package shared

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// newTestProjectService builds a real service on top of any FileStore.
func newTestProjectService(fileStore storage.FileStore) ProjectService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	return NewProjectService(projectRepository, testutil.DiscardLogger(), testutil.FixedClock())
}

func TestInitProjectCreatesAProjectInTheIntakePhase(t *testing.T) {
	service := newTestProjectService(storage.NewMemoryFileStore())

	state, err := service.InitProject(requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if state.Phase != sharedmodels.PhaseIntake {
		t.Errorf("expected phase intake, got %q", state.Phase)
	}
	if !state.CreatedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected created at %v, got %v", testutil.FixedTime, state.CreatedAt)
	}
}

func TestInitProjectTwiceReturnsAlreadyInitialized(t *testing.T) {
	service := newTestProjectService(storage.NewMemoryFileStore())
	_, _ = service.InitProject(requests.InitProjectRequest{Name: "demo"})

	_, err := service.InitProject(requests.InitProjectRequest{Name: "demo"})

	var alreadyInitializedError *sharederrors.ErrProjectAlreadyInitialized
	if !errors.As(err, &alreadyInitializedError) {
		t.Fatalf("expected ErrProjectAlreadyInitialized, got %v", err)
	}
}

func TestInitProjectReturnsSavingErrorWhenStorageFails(t *testing.T) {
	service := newTestProjectService(testutil.FailingFileStore{})

	_, err := service.InitProject(requests.InitProjectRequest{Name: "demo"})

	var savingError *sharederrors.ErrSavingProject
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingProject, got %v", err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Error("expected the original storage error to be kept")
	}
}

func TestGetProjectStatusWithoutProjectReturnsNotFound(t *testing.T) {
	service := newTestProjectService(storage.NewMemoryFileStore())

	_, err := service.GetProjectStatus()

	var notFoundError *sharederrors.ErrProjectNotFound
	if !errors.As(err, &notFoundError) {
		t.Fatalf("expected ErrProjectNotFound, got %v", err)
	}
}

func TestGetProjectStatusReturnsTheSavedProject(t *testing.T) {
	service := newTestProjectService(storage.NewMemoryFileStore())
	_, _ = service.InitProject(requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

	state, err := service.GetProjectStatus()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if state.Name != "demo" || state.Goal != "post to X" {
		t.Errorf("unexpected state: %+v", state)
	}
}

// T40 (R02): `forge init` stores a version 2 state with all eight phases.
func TestInitProjectCreatesAVersionTwoStateWithEveryPhasePending(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestProjectService(fileStore)

	_, err := service.InitProject(requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	storedData, err := fileStore.ReadFile("state.json")
	if err != nil {
		t.Fatalf("expected state.json, got %v", err)
	}
	var storedDocument struct {
		SchemaVersion int                                 `json:"schema_version"`
		Phases        map[string]sharedmodels.PhaseRecord `json:"phases"`
		Gates         []sharedmodels.GateRecord           `json:"gates"`
	}
	if err := json.Unmarshal(storedData, &storedDocument); err != nil {
		t.Fatalf("stored state is not JSON: %v", err)
	}
	if storedDocument.SchemaVersion != 2 || len(storedDocument.Phases) != 8 {
		t.Errorf("expected schema version 2 with 8 phases, got %d with %d", storedDocument.SchemaVersion, len(storedDocument.Phases))
	}
	for phaseName, record := range storedDocument.Phases {
		if record.Status != sharedmodels.PhaseStatusPending || record.Attempts != 0 {
			t.Errorf("phase %s: expected pending with 0 attempts, got %+v", phaseName, record)
		}
	}
	if storedDocument.Gates == nil || len(storedDocument.Gates) != 0 {
		t.Errorf("expected \"gates\": [], got %#v", storedDocument.Gates)
	}
}

// T41 (R03, R04): status of a v1 project is the upgraded v2 state, and the file is not rewritten.
func TestGetProjectStatusUpgradesAVersionOneFileWithoutRewritingIt(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	versionOneData := []byte(`{"schema_version": 1, "name": "demo", "goal": "post to X", "phase": "intake", "created_at": "2026-11-28T09:00:00Z", "updated_at": "2026-11-28T09:00:00Z"}`)
	_ = fileStore.WriteFile("state.json", versionOneData)
	service := newTestProjectService(fileStore)

	state, err := service.GetProjectStatus()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if state.SchemaVersion != 2 || len(state.Phases) != 8 || state.Phases[sharedmodels.PhaseIntake].Status != sharedmodels.PhaseStatusPending {
		t.Errorf("expected a v2 state with 8 phases and intake pending, got %+v", state)
	}
	storedData, _ := fileStore.ReadFile("state.json")
	if !bytes.Equal(storedData, versionOneData) {
		t.Errorf("expected the stored bytes unchanged, got %s", storedData)
	}
}

// T42 (R05, R24): a newer schema is a loading error that keeps ErrUnsupportedProjectStateVersion, exit 1.
func TestGetProjectStatusWithNewerSchemaReturnsLoadingError(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	_ = fileStore.WriteFile("state.json", []byte(`{"schema_version": 99, "name": "demo"}`))
	service := newTestProjectService(fileStore)

	_, err := service.GetProjectStatus()

	var loadingError *sharederrors.ErrLoadingProject
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingProject, got %v", err)
	}
	var unsupportedError *sharederrors.ErrUnsupportedProjectStateVersion
	if !errors.As(err, &unsupportedError) || unsupportedError.FoundVersion != 99 {
		t.Errorf("expected ErrUnsupportedProjectStateVersion for 99, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
}
