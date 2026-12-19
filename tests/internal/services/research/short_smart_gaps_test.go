package research_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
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
	if len(question.Options) == 0 || question.Options[0].Value != "looks right" || !strings.Contains(question.Text, "refuse") {
		t.Errorf("gap screen must offer looks right and refuse: %+v", question)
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

// m7: refusing a must gap by number on the multi-gap screen asks why and whether to override, so one run can pass.
func TestDecideGapsScreenRefusedMustGapAsksReasonAndOverride(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	harness.seedSavedAnalysis(t, []researchmodels.Gap{
		gapTestPendingGap("G1", researchmodels.GapSeverityMust),
		gapTestPendingGap("G2", researchmodels.GapSeverityShould),
		gapTestPendingGap("G3", researchmodels.GapSeverityCould),
	})
	prompter := newScriptedGapPrompter(map[string]string{
		"adopt_all": "refuse 1", "G1_reason": "internal list only", "G1_override": "yes",
	})

	err := harness.service.DecideGaps(prompter)

	requireNoError(t, err, "refusing a must gap with an override")
	if prompter.askedQuestion(t, "G1_reason").Kind != sharedmodels.QuestionKindFreeText {
		t.Errorf("expected G1_reason to be a free-text question")
	}
	if overrideQuestion := prompter.askedQuestion(t, "G1_override"); overrideQuestion.Kind != sharedmodels.QuestionKindConfirm {
		t.Errorf("expected G1_override to be a confirm question, got %+v", overrideQuestion)
	}
	requireGapDecision(t, harness, "G1", researchmodels.GapDecisionRejected, "internal list only", true)
	requireGapDecision(t, harness, "G2", researchmodels.GapDecisionAdopted, "", false)
	requireGapDecision(t, harness, "G3", researchmodels.GapDecisionAdopted, "", false)
	if entries := harness.auditEntriesOfKind(t, "gap_override"); len(entries) != 1 {
		t.Errorf("expected one gap_override audit entry, got %+v", entries)
	}
	if harness.phaseStatus(t, sharedmodels.PhaseResearch) != sharedmodels.PhaseStatusPassed {
		t.Errorf("research status = %q, want passed in the same decide run", harness.phaseStatus(t, sharedmodels.PhaseResearch))
	}
}

// The hn-digest run: gaps that would change what the person asked for (dedupe repeats, an AI block for a no-AI
// list, an approval step that sends nothing) are kept out by the recommended choices; a must gap and gaps that
// only add (fetch-failure handling) are adopted.
func TestDecideGapsRecommendedChoicesKeepThePersonsRequestWhereAGapWouldChangeIt(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	changesShould := gapTestPendingGap("G2", researchmodels.GapSeverityShould)
	changesShould.ChangesRequest = true
	changesMust := gapTestPendingGap("G1", researchmodels.GapSeverityMust)
	changesMust.ChangesRequest = true
	harness.seedSavedAnalysis(t, []researchmodels.Gap{changesMust, changesShould, gapTestPendingGap("G3", researchmodels.GapSeverityCould)})
	prompter := newScriptedGapPrompter(map[string]string{"adopt_all": "looks right"})

	err := harness.service.DecideGaps(prompter)

	requireNoError(t, err, "deciding the gaps")
	question := prompter.askedQuestion(t, "adopt_all")
	if !strings.Contains(question.Text, "2. G2 (should)") || !strings.Contains(question.Text, "keep your request: it would change what you asked for") {
		t.Errorf("screen must say which gap keeps the request: %q", question.Text)
	}
	requireGapDecision(t, harness, "G1", researchmodels.GapDecisionAdopted, "", false)
	requireGapDecision(t, harness, "G2", researchmodels.GapDecisionRejected, "refused on the assumption screen", false)
	requireGapDecision(t, harness, "G3", researchmodels.GapDecisionAdopted, "", false)
}

// "refuse 2 3" refuses both gaps; it used to be read as no number at all and fell back to asking every gap.
func TestDecideGapsRefusesSeveralGapsByNumber(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	harness.seedSavedAnalysis(t, []researchmodels.Gap{
		gapTestPendingGap("G1", researchmodels.GapSeverityShould),
		gapTestPendingGap("G2", researchmodels.GapSeverityShould),
		gapTestPendingGap("G3", researchmodels.GapSeverityCould),
	})
	prompter := newScriptedGapPrompter(map[string]string{"adopt_all": "refuse 2, 3"})

	err := harness.service.DecideGaps(prompter)

	requireNoError(t, err, "deciding the gaps")
	if len(prompter.askedIDs()) != 1 {
		t.Errorf("asked %v, want only the screen", prompter.askedIDs())
	}
	requireGapDecision(t, harness, "G1", researchmodels.GapDecisionAdopted, "", false)
	requireGapDecision(t, harness, "G2", researchmodels.GapDecisionRejected, "refused on the assumption screen", false)
	requireGapDecision(t, harness, "G3", researchmodels.GapDecisionRejected, "refused on the assumption screen", false)
}

// A single gap question recommends keeping the request when the gap would change it, unless it is a must gap.
func TestGapQuestionRecommendsKeepingARequestTheGapWouldChange(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	changing := gapTestPendingGap("G1", researchmodels.GapSeverityCould)
	changing.ChangesRequest = true
	harness.seedSavedAnalysis(t, []researchmodels.Gap{changing})
	prompter := newScriptedGapPrompter(map[string]string{"G1": "reject"})

	_ = harness.service.DecideGaps(prompter)

	if question := prompter.askedQuestion(t, "G1"); question.Recommended != "reject" {
		t.Errorf("recommended = %q, want reject (keep the request)", question.Recommended)
	}
}
