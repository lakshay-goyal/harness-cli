package research_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
)

// n8nTarget and crewAITarget are the target before and after the user changed the framework.
func n8nTarget() *sharedmodels.ProductTarget {
	return &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
}

func crewAITarget() *sharedmodels.ProductTarget {
	return &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
}

// The gap analysis copies the signed target into both files it saves.
func TestAnalyzeGapsCopiesTheSignedTarget(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	harness.seedVerifiedClaims(t, "C1", "C2")
	harness.intents.intent.Target = crewAITarget()

	gapList, err := harness.analyze()

	requireNoError(t, err, "AnalyzeGaps")
	reference, err := harness.researchRepository.FindReference()
	requireNoError(t, err, "loading reference.json")
	if gapList.Target == nil || *gapList.Target != *crewAITarget() || reference.Target == nil || *reference.Target != *crewAITarget() {
		t.Errorf("gaps target = %+v, reference target = %+v; want crewai in both", gapList.Target, reference.Target)
	}
}

// Saved gaps for n8n are analysed again for crewai, and are used again when the framework is the same.
func TestLoadOrAnalyzeGapsReusesOnlyGapsOfTheSignedFramework(t *testing.T) {
	testCases := []struct {
		name          string
		savedTarget   *sharedmodels.ProductTarget
		signedTarget  *sharedmodels.ProductTarget
		expectedCalls int
	}{
		{"same framework", crewAITarget(), crewAITarget(), 0},
		{"another framework", n8nTarget(), crewAITarget(), 1},
		{"old contract without a target", nil, nil, 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newGapTestHarness(t, gapTestOptions{})
			harness.seedSavedAnalysis(t, []researchmodels.Gap{})
			savedGaps, err := harness.researchRepository.FindGaps()
			requireNoError(t, err, "loading gaps.json")
			savedGaps.Target = testCase.savedTarget
			requireNoError(t, harness.researchRepository.SaveGaps(savedGaps), "saving gaps.json")
			harness.intents.intent.Target = testCase.signedTarget

			_, err = harness.service.LoadOrAnalyzeGaps(context.Background(), false)

			requireNoError(t, err, "LoadOrAnalyzeGaps")
			if len(harness.core.requests) != testCase.expectedCalls {
				t.Errorf("the analysis ran %d times, want %d", len(harness.core.requests), testCase.expectedCalls)
			}
		})
	}
}

// The user cannot decide the gaps of the old framework.
func TestDecideGapsRefusesGapsOfAnotherFramework(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	harness.seedSavedAnalysis(t, []researchmodels.Gap{})
	savedGaps, err := harness.researchRepository.FindGaps()
	requireNoError(t, err, "loading gaps.json")
	savedGaps.Target = n8nTarget()
	requireNoError(t, harness.researchRepository.SaveGaps(savedGaps), "saving gaps.json")
	harness.intents.intent.Target = crewAITarget()
	prompter := newScriptedGapPrompter(map[string]string{})

	err = harness.service.DecideGaps(prompter)

	var notFoundError *researcherrors.ErrResearchArtifactNotFound
	if !errors.As(err, &notFoundError) || len(prompter.asked) != 0 {
		t.Errorf("err = %v, questions = %d; want ErrResearchArtifactNotFound and none", err, len(prompter.asked))
	}
}

// Facet progress and claims for n8n are forgotten; every facet runs again for crewai.
func TestRunFacetsStartsAgainForAnotherFramework(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	progress := researchFacetPendingProgress()
	progress.IntentHash = researchFacetTestOtherHash
	progress.Target = n8nTarget()
	for index := range progress.Facets {
		progress.Facets[index].Status = researchmodels.FacetStatusAppended
	}
	researchFacetSeedProgress(t, fixture.memoryStore, progress)
	oldClaim := researchmodels.Claim{ID: "C1", Facet: researchmodels.ClaimFacetPlatform, Claim: "n8n has a nodes panel", Level: researchmodels.ClaimLevelMust}
	requireNoError(t, fixture.repositoryForSeeding().AppendClaims([]researchmodels.Claim{oldClaim}), "seeding the old claim")
	intent := researchFacetSignedIntent()
	intent.Target = crewAITarget()

	claims, err := fixture.service().RunFacets(context.Background(), intent)

	requireNoError(t, err, "RunFacets")
	if fixture.core.totalCalls() != len(researchFacetTestOrder()) {
		t.Errorf("ran %d facets, want all %d again", fixture.core.totalCalls(), len(researchFacetTestOrder()))
	}
	for _, claim := range claims {
		if claim.Claim == oldClaim.Claim {
			t.Error("a claim about the old framework was kept")
		}
	}
	saved, err := fixture.progressRepositoryForChecks().FindFacetProgress()
	requireNoError(t, err, "loading facets.json")
	if saved.Target == nil || saved.Target.Framework != "crewai" || saved.IntentHash != researchFacetTestHash {
		t.Errorf("facets.json is for %+v (%s), want the new contract", saved.Target, saved.IntentHash)
	}
}
