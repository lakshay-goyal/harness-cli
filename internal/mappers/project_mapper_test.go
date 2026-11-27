package mappers

import (
	"testing"
	"time"

	"harness_cli/internal/models"
	"harness_cli/internal/requests"
)

func TestToNewProjectStateStartsInTheIntakePhase(t *testing.T) {
	createdAt := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	request := requests.InitProjectRequest{Name: "demo", Goal: "a goal"}

	state := ToNewProjectState(request, createdAt)

	if state.Phase != models.PhaseIntake {
		t.Errorf("expected phase %q, got %q", models.PhaseIntake, state.Phase)
	}
	if state.SchemaVersion != models.CurrentProjectStateSchemaVersion {
		t.Errorf("expected schema version %d, got %d", models.CurrentProjectStateSchemaVersion, state.SchemaVersion)
	}
	if !state.CreatedAt.Equal(createdAt) || !state.UpdatedAt.Equal(createdAt) {
		t.Error("expected created and updated time to be the given time")
	}
}

func TestToProjectStatusDTOFormatsTheDate(t *testing.T) {
	state := &models.ProjectState{
		Name:      "demo",
		Phase:     models.PhaseDesign,
		CreatedAt: time.Date(2026, 11, 28, 9, 30, 0, 0, time.UTC),
	}

	statusDTO := ToProjectStatusDTO(state)

	if statusDTO.CreatedAt != "2026-11-28 09:30 UTC" {
		t.Errorf("unexpected date format: %q", statusDTO.CreatedAt)
	}
	if statusDTO.Phase != "design" {
		t.Errorf("expected phase design, got %q", statusDTO.Phase)
	}
}
