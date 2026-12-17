package shared_test

import (
	"strings"
	"testing"

	"harness_cli/internal/mappers/sharedmappers"
	shared "harness_cli/internal/services/shared"
)

// T8 (S08-080): the live status line shows phase, label, seconds and total cost in fixed columns.
func TestStatusLineShowsPhaseLabelSecondsAndTotalCost(t *testing.T) {
	line := shared.StatusLine("design", "planning", 12, sharedmappers.CostParts{KnownUSD: 0.11})

	expected := "Design      planning (12 s)      total $0.11"
	if line != expected {
		t.Errorf("expected %q, got %q", expected, line)
	}
}

// T8: an unknown total says "unknown", never $0.00.
func TestStatusLineShowsUnknownCostAsUnknown(t *testing.T) {
	line := shared.StatusLine("build", "writing node", 30, sharedmappers.CostParts{HasUnknown: true})

	if !strings.Contains(line, "total unknown") {
		t.Errorf("expected total unknown, got %q", line)
	}
	if strings.Contains(line, "$0.00") {
		t.Errorf("expected no $0.00 for an unknown cost, got %q", line)
	}
}

// T8: an estimate and Codex calls are shown by the same cost text as everywhere else.
func TestStatusLineShowsEstimatedAndCodexCosts(t *testing.T) {
	cost := sharedmappers.CostParts{KnownUSD: 0.5, UnknownTokens: 800, HasUnknown: true, IsEstimate: true}
	line := shared.StatusLine("", "", 1, cost)

	if !strings.Contains(line, "$0.50 (estimate) + unknown (800 tokens)") {
		t.Errorf("expected the estimate and unknown tokens, got %q", line)
	}
	if !strings.HasPrefix(line, "Forge") || !strings.Contains(line, "working (1 s)") {
		t.Errorf("expected Forge working at 1 s, got %q", line)
	}
}
