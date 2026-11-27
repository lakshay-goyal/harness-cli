package repositories

import (
	"testing"
	"time"

	"harness_cli/internal/models"
	"harness_cli/internal/storage"
)

func TestProjectRepositorySavesAndFindsTheSameState(t *testing.T) {
	repository := NewProjectRepository(storage.NewMemoryFileStore())
	savedState := &models.ProjectState{
		SchemaVersion: 1,
		Name:          "demo",
		Goal:          "a goal",
		Phase:         models.PhaseIntake,
		CreatedAt:     time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
	}

	if err := repository.SaveProjectState(savedState); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	foundState, err := repository.FindProjectState()

	if err != nil {
		t.Fatalf("find failed: %v", err)
	}
	if foundState.Name != savedState.Name || foundState.Phase != savedState.Phase {
		t.Errorf("expected %+v, got %+v", savedState, foundState)
	}
	if !foundState.CreatedAt.Equal(savedState.CreatedAt) {
		t.Errorf("expected created at %v, got %v", savedState.CreatedAt, foundState.CreatedAt)
	}
}

func TestProjectRepositoryReportsWhetherStateExists(t *testing.T) {
	repository := NewProjectRepository(storage.NewMemoryFileStore())

	existsBefore, _ := repository.ProjectStateExists()
	_ = repository.SaveProjectState(&models.ProjectState{Name: "demo"})
	existsAfter, _ := repository.ProjectStateExists()

	if existsBefore {
		t.Error("expected no state before saving")
	}
	if !existsAfter {
		t.Error("expected state after saving")
	}
}
