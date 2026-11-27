package services

import (
	"errors"
	"testing"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// newTestProjectService builds a real service on top of any FileStore.
func newTestProjectService(fileStore storage.FileStore) ProjectService {
	projectRepository := repositories.NewProjectRepository(fileStore)
	return NewProjectService(projectRepository, testutil.DiscardLogger(), testutil.FixedClock())
}

func TestInitProjectCreatesAProjectInTheIntakePhase(t *testing.T) {
	service := newTestProjectService(storage.NewMemoryFileStore())

	state, err := service.InitProject(requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if state.Phase != models.PhaseIntake {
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

	var alreadyInitializedError *apperrors.ErrProjectAlreadyInitialized
	if !errors.As(err, &alreadyInitializedError) {
		t.Fatalf("expected ErrProjectAlreadyInitialized, got %v", err)
	}
}

func TestInitProjectReturnsSavingErrorWhenStorageFails(t *testing.T) {
	service := newTestProjectService(testutil.FailingFileStore{})

	_, err := service.InitProject(requests.InitProjectRequest{Name: "demo"})

	var savingError *apperrors.ErrSavingProject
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

	var notFoundError *apperrors.ErrProjectNotFound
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
