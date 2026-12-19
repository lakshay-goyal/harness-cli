package pipelinecommands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/cli/clitest"
	pipelinecommands "harness_cli/internal/cli/pipelinecommands"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// T6: the progress lines and the summary show the tokens whose price is unknown.
func TestNewCommandShowsAnUnknownCost(t *testing.T) {
	passed := pipelinemodels.PipelineStepData{Step: 1, StepCount: 6, Phase: "intake", Status: "passed", PhaseUnknownCostTokens: 300,
		TotalCostUSD: 0.5, TotalUnknownCostTokens: 800}
	service := &pipelineCommandFakeService{events: []types.Event{pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeStep, passed)}}

	result := clitest.RunCommand(t, pipelinecommands.NewNewCommand(service), "", pipelineCommandGoal)

	expected := "[1/6] intake passed · phase unknown (300 tokens) · total $0.50 + unknown (800 tokens)\n"
	if !strings.Contains(result.Stdout, expected) {
		t.Errorf("expected %q in\n%s", expected, result.Stdout)
	}
}

// D51: a progress line marks an estimate, and a phase of unknown cost without any counted token is never $0.00.
func TestNewCommandMarksAnEstimateAndAnUnknownCostWithoutTokens(t *testing.T) {
	passed := pipelinemodels.PipelineStepData{Step: 1, StepCount: 6, Phase: "intake", Status: "passed", PhaseHasUnknownCost: true, TotalCostUSD: 0.5,
		CostQuality: sharedmodels.CostQuality{HasUnknownCost: true, CostIsEstimate: true}}
	service := &pipelineCommandFakeService{events: []types.Event{pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeStep, passed)}}

	result := clitest.RunCommand(t, pipelinecommands.NewNewCommand(service), "", pipelineCommandGoal)

	expected := "[1/6] intake passed · phase unknown · total $0.50 (estimate) + unknown\n"
	if !strings.Contains(result.Stdout, expected) {
		t.Errorf("expected %q in\n%s", expected, result.Stdout)
	}
}

// D97: Codex calls have no price, so the line names them the way /cost does and never says $0.00 for them alone.
// Scripted judges count nowhere, so a phase with only those really costs $0.00.
func TestNewCommandShowsCodexCallsInsteadOfZeroDollars(t *testing.T) {
	testCases := []struct {
		name     string
		data     pipelinemodels.PipelineStepData
		expected string
	}{
		{"only Codex calls", pipelinemodels.PipelineStepData{PhaseCodexCalls: 14, PhaseCodexTokens: 230000, TotalCodexCalls: 15, TotalCodexTokens: 231000},
			"phase Codex: 14 calls, 230,000 tokens, no price · total Codex: 15 calls, 231,000 tokens, no price\n"},
		{"dollars and Codex calls", pipelinemodels.PipelineStepData{PhaseCostUSD: 0.2, TotalCostUSD: 0.5, PhaseCodexCalls: 1, PhaseCodexTokens: 900,
			TotalCodexCalls: 1, TotalCodexTokens: 900},
			"phase $0.20 + Codex: 1 call, 900 tokens, no price · total $0.50 + Codex: 1 call, 900 tokens, no price\n"},
		{"an unknown run and Codex calls", pipelinemodels.PipelineStepData{PhaseHasUnknownCost: true, PhaseCodexCalls: 1, PhaseCodexTokens: 900, TotalCostUSD: 0.5},
			"phase unknown + Codex: 1 call, 900 tokens, no price · total $0.50\n"},
		{"no Codex call", pipelinemodels.PipelineStepData{TotalCostUSD: 0.5}, "phase $0.00 · total $0.50\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.data.Step, testCase.data.StepCount, testCase.data.Phase, testCase.data.Status = 5, 6, "verify", "passed"
			service := &pipelineCommandFakeService{events: []types.Event{pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeStep, testCase.data)}}

			result := clitest.RunCommand(t, pipelinecommands.NewNewCommand(service), "", pipelineCommandGoal)

			if expected := "[5/6] verify passed · " + testCase.expected; !strings.Contains(result.Stdout, expected) {
				t.Errorf("expected %q in\n%s", expected, result.Stdout)
			}
		})
	}
}
