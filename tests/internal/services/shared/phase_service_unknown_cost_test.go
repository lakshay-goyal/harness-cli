package shared_test

import (
	"testing"

	"harness_cli/internal/testutil"
)

// T2: unknown-cost tokens add up in state.json and never change the USD build cost.
func TestAddUnknownCostTokensAddsUpAndLeavesTheBuildCostAlone(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())
	requireNoError(t, service.AddBuildCost(0.25), "adding 0.25")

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
