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
