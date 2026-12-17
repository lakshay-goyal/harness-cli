package sharedmappers_test

import (
	"strings"
	"testing"

	sharedmappers "harness_cli/internal/mappers/sharedmappers"
)

// T6: a cost text shows the known sum and the tokens without a price, and never $0.00 for an unknown price.
func TestCostTextShowsTheKnownSumAndTheUnknownTokens(t *testing.T) {
	testCases := []struct {
		name     string
		parts    sharedmappers.CostParts
		expected string
	}{
		{name: "all known", parts: sharedmappers.CostParts{KnownUSD: 0.42}, expected: "$0.42"},
		{name: "nothing used", expected: "$0.00"},
		{name: "under half a cent", parts: sharedmappers.CostParts{KnownUSD: 0.0049}, expected: "<$0.01"},
		{name: "half a cent", parts: sharedmappers.CostParts{KnownUSD: 0.0051}, expected: "$0.01"},
		{name: "estimate under half a cent", parts: sharedmappers.CostParts{KnownUSD: 0.0001, IsEstimate: true}, expected: "<$0.01 (estimate)"},
		{name: "all unknown", parts: sharedmappers.CostParts{UnknownTokens: 2000}, expected: "unknown (2000 tokens)"},
		{name: "both", parts: sharedmappers.CostParts{KnownUSD: 0.42, UnknownTokens: 2000}, expected: "$0.42 + unknown (2000 tokens)"},
		{name: "unknown without a counted token", parts: sharedmappers.CostParts{HasUnknown: true}, expected: "unknown"},
		{name: "known and unknown without a counted token", parts: sharedmappers.CostParts{KnownUSD: 0.42, HasUnknown: true}, expected: "$0.42 + unknown"},
		{name: "estimate", parts: sharedmappers.CostParts{KnownUSD: 0.42, IsEstimate: true}, expected: "$0.42 (estimate)"},
		{name: "estimate and unknown", parts: sharedmappers.CostParts{KnownUSD: 0.42, UnknownTokens: 2000, HasUnknown: true, IsEstimate: true}, expected: "$0.42 (estimate) + unknown (2000 tokens)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if text := sharedmappers.CostText(testCase.parts); text != testCase.expected {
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
