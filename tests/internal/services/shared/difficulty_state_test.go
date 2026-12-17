package shared_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T10: an old state.json without a difficulty loads and uses number 3.
func TestOldStateWithoutDifficultyLoadsAndUsesThree(t *testing.T) {
	oldState := []byte(`{"schema_version":3,"name":"old","goal":"send a digest","phase":"intake","phases":{},"gates":[],"build_cost_usd":0,"legacy_build_cost_usd":0,"unknown_cost_tokens":0,"created_at":"2026-11-28T09:00:00Z","updated_at":"2026-11-28T09:00:00Z"}`)
	state, err := sharedrepositories.DecodeProjectState(oldState)
	if err != nil {
		t.Fatalf("decode old state: %v", err)
	}
	if state.Difficulty != nil {
		t.Errorf("expected no difficulty in old state, got %+v", state.Difficulty)
	}
	if number := shared.ThinkingNumberForState(state); number != 3 {
		t.Errorf("missing number must use 3, got %d", number)
	}
}

// T10: two process handles on one project do not lose the saved number or other state changes.
func TestTwoProcessHandlesKeepTheDifficulty(t *testing.T) {
	folder := t.TempDir()
	newHandle := func() types.PhaseService {
		store := storage.NewLocalFileStore(folder)
		repo := sharedrepositories.NewProjectRepository(store)
		phase := shared.NewPhaseService(repo, sharedrepositories.NewAuditRepository(store), testutil.DiscardLogger(), testutil.FixedClock())
		return shared.NewLockedPhaseService(phase, storage.AsLockingFileStore(store), testutil.DiscardLogger())
	}
	store := storage.NewLocalFileStore(folder)
	repo := sharedrepositories.NewProjectRepository(store)
	initial := &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Goal: "send a digest",
		Phase: sharedmodels.PhaseIntake, Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{},
	}
	if err := repo.SaveProjectState(initial); err != nil {
		t.Fatalf("save initial state: %v", err)
	}
	first := newHandle()
	second := newHandle()
	if err := first.StartPhase(sharedmodels.PhaseIntake); err != nil {
		t.Fatalf("start intake: %v", err)
	}
	score := sharedmodels.ComplexityScore{Number: 4, Points: 8, SetBy: sharedmodels.ComplexitySetByForge}
	if err := first.SetDifficulty(score); err != nil {
		t.Fatalf("set difficulty: %v", err)
	}
	if err := second.AddBuildCost(0.25, true); err != nil {
		t.Fatalf("add cost: %v", err)
	}
	state, err := second.CurrentState()
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	if state.Difficulty == nil || state.Difficulty.Number != 4 {
		t.Errorf("expected difficulty 4 to stay, got %+v", state.Difficulty)
	}
	if state.BuildCostUSD != 0.25 {
		t.Errorf("expected build cost 0.25 to stay, got %v", state.BuildCostUSD)
	}
	raw, _ := json.Marshal(state.Difficulty)
	if string(raw) == "" {
		t.Errorf("difficulty must marshal")
	}
}
