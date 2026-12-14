package research_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
)

// Branch review B13: when the pipeline already started research, the gap analysis and the gap decisions run inside
// it: research keeps one attempt and no "resuming" warning is logged. Started fresh, the analysis starts research.
func TestGapStepsInsideARunningResearchKeepOneAttempt(t *testing.T) {
	t.Run("research already running", func(t *testing.T) {
		harness := newGapTestHarness(t, gapTestOptions{})
		harness.seedVerifiedClaims(t, "C1", "C2")
		requireNoError(t, harness.phaseService.StartPhase(sharedmodels.PhaseResearch), "starting research as the pipeline does")
		prompter := newScriptedGapPrompter(map[string]string{"adopt_all": "yes"})

		_, analyzeError := harness.service.LoadOrAnalyzeGaps(context.Background(), false)
		decideError := harness.service.DecideGaps(prompter)

		requireNoError(t, analyzeError, "analysing the gaps")
		requireNoError(t, decideError, "deciding the gaps")
		state, err := harness.phaseService.CurrentState()
		requireNoError(t, err, "reading the state")
		if research := state.Phases[sharedmodels.PhaseResearch]; research.Attempts != 1 || research.ResumedAt != nil {
			t.Errorf("expected one attempt and no resume, got %+v", research)
		}
		if strings.Contains(harness.logOutput.String(), "resuming a phase") {
			t.Errorf("expected no resume warning, got %s", harness.logOutput.String())
		}
	})

	t.Run("research not started", func(t *testing.T) {
		harness := newGapTestHarness(t, gapTestOptions{})
		harness.seedVerifiedClaims(t, "C1", "C2")

		_, err := harness.service.LoadOrAnalyzeGaps(context.Background(), false)

		requireNoError(t, err, "analysing the gaps")
		if harness.phaseStatus(t, sharedmodels.PhaseResearch) != sharedmodels.PhaseStatusRunning {
			t.Errorf("expected research started, got %q", harness.phaseStatus(t, sharedmodels.PhaseResearch))
		}
	})
}
