package sharedrepositories_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

// T05 (R01): a version 2 state with phases, pointer times, gates and a cost comes back the same.
func TestProjectRepositorySavesAndFindsTheSameState(t *testing.T) {
	repository := sharedrepositories.NewProjectRepository(storage.NewMemoryFileStore())
	startedAt := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	finishedAt := time.Date(2026, 11, 28, 9, 5, 0, 0, time.UTC)
	savedState := &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Name:          "demo",
		Goal:          "a goal",
		Phase:         sharedmodels.PhaseResearch,
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
			sharedmodels.PhaseIntake:   {Status: sharedmodels.PhaseStatusPassed, Attempts: 1, StartedAt: &startedAt, FinishedAt: &finishedAt},
			sharedmodels.PhaseResearch: {Status: sharedmodels.PhaseStatusBlocked, Attempts: 2, StartedAt: &finishedAt, BlockedReason: "no sources"},
		},
		Gates: []sharedmodels.GateRecord{
			{Gate: sharedmodels.GateIntentSigned, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: finishedAt, Note: "ok"},
		},
		BuildCostUSD: 0.42,
		CreatedAt:    startedAt,
		UpdatedAt:    finishedAt,
	}

	if err := repository.SaveProjectState(savedState); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	foundState, err := repository.FindProjectState()

	if err != nil {
		t.Fatalf("find failed: %v", err)
	}
	if foundState.SchemaVersion != 2 || foundState.Name != savedState.Name || foundState.Phase != savedState.Phase {
		t.Errorf("expected %+v, got %+v", savedState, foundState)
	}
	if !foundState.CreatedAt.Equal(savedState.CreatedAt) || !foundState.UpdatedAt.Equal(savedState.UpdatedAt) {
		t.Errorf("expected times %v and %v, got %v and %v", savedState.CreatedAt, savedState.UpdatedAt, foundState.CreatedAt, foundState.UpdatedAt)
	}
	intake := foundState.Phases[sharedmodels.PhaseIntake]
	if intake.Status != sharedmodels.PhaseStatusPassed || intake.Attempts != 1 || intake.StartedAt == nil || !intake.StartedAt.Equal(startedAt) || intake.FinishedAt == nil || !intake.FinishedAt.Equal(finishedAt) {
		t.Errorf("unexpected intake record %+v", intake)
	}
	research := foundState.Phases[sharedmodels.PhaseResearch]
	if research.Status != sharedmodels.PhaseStatusBlocked || research.BlockedReason != "no sources" || research.ResumedAt != nil {
		t.Errorf("unexpected research record %+v", research)
	}
	if len(foundState.Gates) != 1 || foundState.Gates[0].Gate != sharedmodels.GateIntentSigned || foundState.Gates[0].Note != "ok" || !foundState.Gates[0].DecidedAt.Equal(finishedAt) {
		t.Errorf("unexpected gates %+v", foundState.Gates)
	}
	if foundState.BuildCostUSD != 0.42 {
		t.Errorf("expected build cost 0.42, got %v", foundState.BuildCostUSD)
	}
}

func TestProjectRepositoryReportsWhetherStateExists(t *testing.T) {
	repository := sharedrepositories.NewProjectRepository(storage.NewMemoryFileStore())

	existsBefore, _ := repository.ProjectStateExists()
	_ = repository.SaveProjectState(&sharedmodels.ProjectState{Name: "demo"})
	existsAfter, _ := repository.ProjectStateExists()

	if existsBefore {
		t.Error("expected no state before saving")
	}
	if !existsAfter {
		t.Error("expected state after saving")
	}
}

// T06 (R03, R04): a v1 file is found as a v2 model, and the stored bytes are not rewritten.
func TestProjectRepositoryUpgradesAVersionOneFileOnLoad(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	versionOneData := versionOneState("design")
	if err := fileStore.WriteFile("state.json", versionOneData); err != nil {
		t.Fatalf("could not write the v1 file: %v", err)
	}
	repository := sharedrepositories.NewProjectRepository(fileStore)

	foundState, err := repository.FindProjectState()

	if err != nil {
		t.Fatalf("find failed: %v", err)
	}
	if foundState.SchemaVersion != 2 || len(foundState.Phases) != 8 {
		t.Errorf("expected a version 2 state with 8 phases, got version %d with %d phases", foundState.SchemaVersion, len(foundState.Phases))
	}
	if foundState.Phases[sharedmodels.PhaseResearch].Status != sharedmodels.PhaseStatusPassed || foundState.Phases[sharedmodels.PhaseDesign].Status != sharedmodels.PhaseStatusPending {
		t.Errorf("expected research passed and design pending, got %+v", foundState.Phases)
	}
	storedData, err := fileStore.ReadFile("state.json")
	if err != nil || !bytes.Equal(storedData, versionOneData) {
		t.Errorf("expected the stored bytes unchanged, got %q (err %v)", storedData, err)
	}
}

// T07 (R05): FindProjectState returns the typed newer-version error.
func TestProjectRepositoryFindReturnsUnsupportedVersionError(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	_ = fileStore.WriteFile("state.json", []byte(`{"schema_version": 3, "name": "demo"}`))
	repository := sharedrepositories.NewProjectRepository(fileStore)

	_, err := repository.FindProjectState()

	var unsupportedError *sharederrors.ErrUnsupportedProjectStateVersion
	if !errors.As(err, &unsupportedError) {
		t.Fatalf("expected ErrUnsupportedProjectStateVersion, got %v", err)
	}
	if unsupportedError.FoundVersion != 3 {
		t.Errorf("expected found version 3, got %d", unsupportedError.FoundVersion)
	}
}

// T51 (R06, edge case E03): a v2 file with a field of the wrong type is corrupt, not a raw decode error.
func TestProjectRepositoryFindReportsWrongFieldTypesAsCorrupt(t *testing.T) {
	testCases := []struct {
		name string
		data string
	}{
		{name: "status is a number", data: `{"schema_version": 2, "name": "demo", "phase": "intake", "phases": {"intake": {"status": 5, "attempts": 0}}}`},
		{name: "attempts is text", data: `{"schema_version": 2, "name": "demo", "phase": "intake", "phases": {"intake": {"status": "pending", "attempts": "x"}}}`},
		{name: "created_at is not a time", data: `{"schema_version": 2, "name": "demo", "phase": "intake", "created_at": "yesterday"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			_ = fileStore.WriteFile("state.json", []byte(testCase.data))
			repository := sharedrepositories.NewProjectRepository(fileStore)

			_, err := repository.FindProjectState()

			_ = requireProjectStateCorrupt(t, err)
		})
	}
}
