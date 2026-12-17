package sharedmappers_test

import (
	"testing"

	sharedmappers "harness_cli/internal/mappers/sharedmappers"

	"harness_cli/internal/models/sharedmodels"
)

// Needs sharedmappers.CodexUsageText and the Codex fields of the project state and status DTO (feature 012, slice 2).

// T5 (S08-010): Codex has no price, so it has its own line: calls and tokens, then "no price".
func TestCodexUsageTextShowsCallsAndTokensWithoutAPrice(t *testing.T) {
	testCases := []struct {
		name     string
		calls    int
		tokens   int
		expected string
	}{
		{"many calls", 14, 230000, "Codex: 14 calls, 230,000 tokens, no price"},
		{"one call", 1, 1200, "Codex: 1 call, 1,200 tokens, no price"},
		{"a small count has no separator", 3, 950, "Codex: 3 calls, 950 tokens, no price"},
		{"no calls gives no line", 0, 0, ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			text := sharedmappers.CodexUsageText(testCase.calls, testCase.tokens)

			if text != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, text)
			}
		})
	}
}

// T5: the status DTO carries the Codex calls and tokens next to, never inside, the known cost.
func TestToProjectStatusDTOKeepsCodexUsageApartFromTheCost(t *testing.T) {
	state := &sharedmodels.ProjectState{Name: "demo", BuildCostUSD: 1.5, CodexCalls: 14, CodexTokens: 230000}

	statusDTO := sharedmappers.ToProjectStatusDTO(state)

	if statusDTO.CodexCalls != 14 || statusDTO.CodexTokens != 230000 || statusDTO.BuildCostUSD != 1.5 {
		t.Errorf("expected 14 calls, 230000 tokens and a cost of 1.5, got %+v", statusDTO)
	}
}
