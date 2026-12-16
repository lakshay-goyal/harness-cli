package design_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/testutil"
)

// saveIntentForFramework puts a target for the framework into the harness's contract.
func saveIntentForFramework(t *testing.T, harness *designTestHarness, framework string) {
	t.Helper()
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	requireNoError(t, intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent), "saving the intent")
}

// No model may write the target: the signed one is saved over the one the architect wrote.
func TestProposeVariantsSavesTheSignedTargetOverTheArchitectsOne(t *testing.T) {
	harness := newDesignTestHarness(t)
	saveIntentForFramework(t, harness, "crewai")
	proposal := designTestProposal(t, designmodels.VariantLetterA)
	proposal.Spec.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nCloud}
	proposalJSON, err := json.Marshal(proposal)
	requireNoError(t, err, "writing the proposal")
	harness.coreAdapter.replies[designmodels.VariantLetterA] = []designCoreReply{{structuredOutput: string(proposalJSON)}}

	variants, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	for _, variant := range variants {
		saved, loadErr := newTestSpecService(harness.memoryStore).GetSpec(variant.Record.SpecPath)
		requireNoError(t, loadErr, "loading the saved spec")
		if saved.Target == nil || saved.Target.Framework != "crewai" || saved.Target.Hosting != sharedmodels.HostingThisComputer {
			t.Errorf("variant %s is for %+v, want the signed crewai target", variant.Record.Letter, saved.Target)
		}
	}
}

// Design never starts from research about another framework than the signed one.
func TestDesignRefusesResearchForAnotherFramework(t *testing.T) {
	testCases := []struct {
		name            string
		researchTarget  *sharedmodels.ProductTarget
		expectedMessage string
	}{
		{"research for n8n", &sharedmodels.ProductTarget{Framework: "n8n"}, "the saved research is for n8n, but the signed contract is for crewai; run the research again"},
		{"research that names no framework", nil, "the saved research is for an unknown framework, but the signed contract is for crewai; run the research again"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			saveIntentForFramework(t, harness, "crewai")
			gapList := testutil.NewTestGapList(nil)
			gapList.Target = testCase.researchTarget
			requireNoError(t, researchrepositories.NewResearchRepository(harness.memoryStore).SaveGaps(gapList), "saving gaps.json")

			_, err := harness.newService().ProposeVariants(context.Background(), 2)

			if err == nil || err.Error() != testCase.expectedMessage {
				t.Fatalf("err = %v, want %q", err, testCase.expectedMessage)
			}
			if len(harness.coreAdapter.requests) != 0 {
				t.Errorf("the architect ran %d times, want never", len(harness.coreAdapter.requests))
			}
		})
	}
}

// m1: picking a variant checks the framework first, without a person, and picks nothing when it does not match.
func TestPickVariantChecksTheFrameworkFirst(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	mismatch := sharederrors.NewErrFrameworkMismatch("n8n", "crewai")
	changeService := &testutil.FakeFrameworkChangeService{CheckError: mismatch}
	harness.frameworkChangeService = changeService

	err := harness.newService().PickVariant(designmodels.VariantLetterB)

	if !errors.Is(err, mismatch) {
		t.Errorf("err = %v, want the mismatch", err)
	}
	if len(changeService.Prompters) != 1 || changeService.Prompters[0] != nil {
		t.Errorf("checked with %v, want once without a person", changeService.Prompters)
	}
	designRequireNothingPicked(t, harness)
}
