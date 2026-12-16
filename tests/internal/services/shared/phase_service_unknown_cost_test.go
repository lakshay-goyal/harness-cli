package shared_test

import (
	"testing"

	"harness_cli/internal/testutil"
)

// T2: unknown-cost tokens add up in state.json and never change the USD build cost.
func TestAddUnknownCostTokensAddsUpAndLeavesTheBuildCostAlone(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())
	requireNoError(t, service.AddBuildCost(0.25, false), "adding 0.25")

	firstError := service.AddUnknownCostTokens(1500)
	secondError := service.AddUnknownCostTokens(500)

	requireNoError(t, firstError, "adding 1500 tokens")
	requireNoError(t, secondError, "adding 500 tokens")
	state := loadStoredState(t, fileStore)
	if state.UnknownCostTokens != 2000 || state.BuildCostUSD != 0.25 {
		t.Errorf("expected 2000 unknown tokens and build cost 0.25, got %d and %v", state.UnknownCostTokens, state.BuildCostUSD)
	}
}

// T2: a negative token count is invalid input and the total stays.
func TestAddUnknownCostTokensRejectsANegativeCount(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())
	requireNoError(t, service.AddUnknownCostTokens(10), "adding 10 tokens")

	err := service.AddUnknownCostTokens(-1)

	_ = requireInvalidInputField(t, err, "tokens")
	if tokens := loadStoredState(t, fileStore).UnknownCostTokens; tokens != 10 {
		t.Errorf("expected the total to stay 10, got %d", tokens)
	}
}

// Validation finding 1: an unknown cost without a counted token is saved as unknown, not as nothing.
func TestAddUnknownCostTokensOfZeroMarksTheCostAsUnknown(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	requireNoError(t, service.AddUnknownCostTokens(0), "adding 0 tokens")

	if state := loadStoredState(t, fileStore); !state.HasUnknownCost || state.UnknownCostTokens != 0 {
		t.Errorf("expected an unknown cost with 0 tokens, got %v and %d", state.HasUnknownCost, state.UnknownCostTokens)
	}
}

// D51: one estimate makes the build cost an estimate, and a later exact cost does not undo that.
func TestAddBuildCostKeepsTheEstimateMark(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	requireNoError(t, service.AddBuildCost(0.25, false), "adding an exact cost")
	isEstimateBefore := loadStoredState(t, fileStore).CostIsEstimate
	requireNoError(t, service.AddBuildCost(0.25, true), "adding an estimate")
	requireNoError(t, service.AddBuildCost(0.25, false), "adding an exact cost")

	if state := loadStoredState(t, fileStore); isEstimateBefore || !state.CostIsEstimate {
		t.Errorf("expected the mark only after the estimate, got %v then %v", isEstimateBefore, state.CostIsEstimate)
	}
}
