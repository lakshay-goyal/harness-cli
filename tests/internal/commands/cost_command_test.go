package commands_test

import (
	"strings"
	"testing"

	commands "harness_cli/internal/commands"
	"harness_cli/internal/types"
)

// T6: /cost shows the known cost and the tokens without a price.
func TestUsageSummaryShowsTokensWithoutAPrice(t *testing.T) {
	usage := types.SessionUsage{PromptTokens: 1500, CompletionTokens: 500, CostUSD: 0.25, UnknownCostTokens: 1200}

	summary := commands.UsageSummary("qwen/qwen4-35b-a3b", usage)

	if !strings.HasSuffix(summary, " · $0.25 + unknown (1200 tokens)") {
		t.Errorf("expected the known and the unknown cost at the end, got %q", summary)
	}
}

// D51: a chat call that ended without any usage has an unknown cost, never $0.00.
func TestUsageSummaryNeverShowsZeroForAnUnknownCost(t *testing.T) {
	summary := commands.UsageSummary("qwen/qwen4-35b-a3b", types.SessionUsage{HasUnknownCost: true})

	if !strings.HasSuffix(summary, " · unknown") {
		t.Errorf("expected an unknown cost at the end, got %q", summary)
	}
}
