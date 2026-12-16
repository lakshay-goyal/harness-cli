package sharedmappers_test

import (
	"strings"
	"testing"

	sharedmappers "harness_cli/internal/mappers/sharedmappers"
)

// T6: a cost text shows the known sum and the tokens without a price, and never $0.00 for an unknown price.
func TestCostTextShowsTheKnownSumAndTheUnknownTokens(t *testing.T) {
	testCases := []struct {
		name              string
		knownCostUSD      float64
		unknownCostTokens int
		expected          string
	}{
		{name: "all known", knownCostUSD: 0.42, expected: "$0.42"},
		{name: "nothing used", expected: "$0.00"},
		{name: "all unknown", unknownCostTokens: 2000, expected: "unknown (2000 tokens)"},
		{name: "both", knownCostUSD: 0.42, unknownCostTokens: 2000, expected: "$0.42 + unknown (2000 tokens)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if text := sharedmappers.CostText(testCase.knownCostUSD, testCase.unknownCostTokens); text != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, text)
			}
		})
	}
}

// T6: a legacy cost says that it is not exact and not in the total.
func TestLegacyCostTextSaysItIsNotInTheTotal(t *testing.T) {
	text := sharedmappers.LegacyCostText(0.42)

	if !strings.HasPrefix(text, "$0.42 ") || !strings.Contains(text, "not in the total") {
		t.Errorf("expected $0.42 marked as outside the total, got %q", text)
	}
}
