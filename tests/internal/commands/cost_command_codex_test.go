package commands_test

import (
	"strings"
	"testing"

	commands "harness_cli/internal/commands"
	"harness_cli/internal/types"
)

// Needs SessionUsage.CodexCalls and CodexTokens (feature 012, slice 2).

// T5 (S08-010): /cost shows Codex on its own line, and the total keeps its own cost text.
func TestUsageSummaryShowsCodexOnItsOwnLine(t *testing.T) {
	usage := types.SessionUsage{PromptTokens: 1500, CompletionTokens: 500, CostUSD: 0.25, CodexCalls: 14, CodexTokens: 230000}

	summary := commands.UsageSummary("qwen/qwen4-35b-a3b", usage)

	lines := strings.Split(summary, "\n")
	if len(lines) != 2 || lines[1] != "Codex: 14 calls, 230,000 tokens, no price" {
		t.Errorf("expected the Codex line second, got %q", summary)
	}
	if !strings.HasSuffix(lines[0], " · $0.25") {
		t.Errorf("expected the first line to keep the known cost $0.25, got %q", lines[0])
	}
}

// T5: a session without Codex calls has no Codex line.
func TestUsageSummaryWithoutCodexHasNoCodexLine(t *testing.T) {
	summary := commands.UsageSummary("qwen/qwen4-35b-a3b", types.SessionUsage{PromptTokens: 10, CompletionTokens: 5, CostUSD: 0.25})

	if strings.Contains(summary, "Codex") || strings.Contains(summary, "\n") {
		t.Errorf("expected one line without Codex, got %q", summary)
	}
}

// T5: Codex tokens are never added to an unknown or known cost: unknown stays "unknown", not $0.
func TestUsageSummaryWithCodexAndAnUnknownCostStillSaysUnknown(t *testing.T) {
	summary := commands.UsageSummary("m", types.SessionUsage{HasUnknownCost: true, CodexCalls: 2, CodexTokens: 4000})

	firstLine := strings.Split(summary, "\n")[0]
	if !strings.HasSuffix(firstLine, " · unknown") || strings.Contains(firstLine, "$0") {
		t.Errorf("expected an unknown cost, never $0, got %q", firstLine)
	}
}
