package research_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/researchmodels"
)

// T4: research gaps are shown as one numbered list with their effect; looks right adopts all, and refusing one
// by number keeps the others adopted.
func TestDecideGapsShowsNumberedScreenAndRefusesOneByNumber(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	harness.seedSavedAnalysis(t, []researchmodels.Gap{
		gapTestPendingGap("G1", researchmodels.GapSeverityMust),
		gapTestPendingGap("G2", researchmodels.GapSeverityShould),
		gapTestPendingGap("G3", researchmodels.GapSeverityCould),
	})
	prompter := newScriptedGapPrompter(map[string]string{"adopt_all": "refuse 2"})

	err := harness.service.DecideGaps(prompter)

	requireNoError(t, err, "deciding the gaps")
	question := prompter.askedQuestion(t, "adopt_all")
	if !strings.Contains(question.Text, "1. G1") || !strings.Contains(question.Text, "2. G2") || !strings.Contains(question.Text, "3. G3") {
		t.Errorf("gap screen must number the gaps: %q", question.Text)
	}
	if !strings.Contains(question.Text, "looks right") || !strings.Contains(question.Text, "refuse") {
		t.Errorf("gap screen must offer looks right and refuse: %q", question.Text)
	}
	requireGapDecision(t, harness, "G1", researchmodels.GapDecisionAdopted, "", false)
	requireGapDecision(t, harness, "G2", researchmodels.GapDecisionRejected, "refused on the assumption screen", false)
	requireGapDecision(t, harness, "G3", researchmodels.GapDecisionAdopted, "", false)
}

// T4: looks right on the numbered gap screen adopts every gap with no more questions.
func TestDecideGapsLooksRightAdoptsAllGaps(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	harness.seedSavedAnalysis(t, []researchmodels.Gap{
		gapTestPendingGap("G1", researchmodels.GapSeverityMust),
		gapTestPendingGap("G2", researchmodels.GapSeverityShould),
	})
	prompter := newScriptedGapPrompter(map[string]string{"adopt_all": "looks right"})

	err := harness.service.DecideGaps(prompter)

	requireNoError(t, err, "deciding the gaps")
	if len(prompter.askedIDs()) != 1 || prompter.askedIDs()[0] != "adopt_all" {
		t.Errorf("expected only the gap screen asked, got %v", prompter.askedIDs())
	}
	requireGapDecision(t, harness, "G1", researchmodels.GapDecisionAdopted, "", false)
	requireGapDecision(t, harness, "G2", researchmodels.GapDecisionAdopted, "", false)
}
