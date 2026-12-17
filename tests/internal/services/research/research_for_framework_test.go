package research_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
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

// M2: progress from before the target existed names no framework. It is used while its contract is the signed one, and
// forgotten when the user signed again for another framework, so research never gets stuck on it.
func TestRunFacetsWithProgressThatNamesNoFramework(t *testing.T) {
	typeScriptTarget := &sharedmodels.ProductTarget{Framework: "typescript", Hosting: sharedmodels.HostingThisComputer}
	testCases := []struct {
		name         string
		progressHash string
		signedTarget *sharedmodels.ProductTarget
		expectedRuns int
	}{
		{"signed again for n8n", researchFacetTestOtherHash, n8nTarget(), len(researchFacetTestOrder())},
		{"an old python answer signed again for typescript", researchFacetTestOtherHash, typeScriptTarget, len(researchFacetTestOrder())},
		{"the same old contract", researchFacetTestHash, nil, 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			progress := researchFacetPendingProgress()
			progress.IntentHash = testCase.progressHash
			for index := range progress.Facets {
				progress.Facets[index].Status = researchmodels.FacetStatusAppended
			}
			researchFacetSeedProgress(t, fixture.memoryStore, progress)
			intent := researchFacetSignedIntent()
			intent.Target = testCase.signedTarget

			_, err := fixture.service().RunFacets(context.Background(), intent)

			requireNoError(t, err, "RunFacets")
			if fixture.core.totalCalls() != testCase.expectedRuns {
				t.Errorf("ran %d facets, want %d", fixture.core.totalCalls(), testCase.expectedRuns)
			}
		})
	}
}

// m1: refreshing and deciding the gaps check the framework first. The refresh has nobody to ask; the decision has its
// own person. Nothing is asked, paid or saved when the framework does not match.
func TestGapStepsCheckTheFrameworkFirst(t *testing.T) {
	mismatch := sharederrors.NewErrFrameworkMismatch("n8n", "crewai")
	t.Run("refresh while research is running", func(t *testing.T) {
		changeService := &testutil.FakeFrameworkChangeService{CheckError: mismatch}
		harness := newGapTestHarness(t, gapTestOptions{frameworkChangeService: changeService})
		harness.seedVerifiedClaims(t, "C1", "C2")

		_, err := harness.service.LoadOrAnalyzeGaps(context.Background(), true)

		if !errors.Is(err, mismatch) || len(harness.core.requests) != 0 {
			t.Errorf("err = %v, researcher calls = %d; want the mismatch and none", err, len(harness.core.requests))
		}
		if len(changeService.Prompters) != 1 || changeService.Prompters[0] != nil {
			t.Errorf("checked with %v, want once without a person", changeService.Prompters)
		}
	})
	t.Run("decide", func(t *testing.T) {
		changeService := &testutil.FakeFrameworkChangeService{CheckError: mismatch}
		harness := newGapTestHarness(t, gapTestOptions{frameworkChangeService: changeService})
		harness.seedSavedAnalysis(t, []researchmodels.Gap{})
		prompter := newScriptedGapPrompter(map[string]string{})

		err := harness.service.DecideGaps(prompter)

		if !errors.Is(err, mismatch) || len(prompter.asked) != 0 {
			t.Errorf("err = %v, questions = %d; want the mismatch and none", err, len(prompter.asked))
		}
		if len(changeService.Prompters) != 1 || changeService.Prompters[0] != types.Prompter(prompter) {
			t.Errorf("checked with %v, want once with the person who decides", changeService.Prompters)
		}
	})
}

// F07: forgetting the saved research is shown to the person as a notice, not only written to the log.
func TestForgettingTheSavedResearchSendsANotice(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	progress := researchFacetPendingProgress()
	progress.IntentHash = researchFacetTestOtherHash
	progress.Target = n8nTarget()
	researchFacetSeedProgress(t, fixture.memoryStore, progress)
	intent := researchFacetSignedIntent()
	intent.Target = crewAITarget()

	_, err := fixture.service().RunFacets(context.Background(), intent)

	requireNoError(t, err, "RunFacets")
	foundNotice := false
	for _, event := range fixture.sink.events {
		if event.Type == "assistant_text" && strings.Contains(string(event.Data), "research") && strings.Contains(string(event.Data), `"notice":true`) {
			foundNotice = true
		}
	}
	if !foundNotice {
		t.Errorf("events = %+v, want a notice that the saved research is not used", fixture.sink.events)
	}
}
