package pipeline_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	pipeline "harness_cli/internal/services/pipeline"
	"harness_cli/internal/types"
)

// slice28FakeFocusedResearcher records production use of the focused sequential researcher.
type slice28FakeFocusedResearcher struct {
	fixture *pipelineTestFixture
	calls   int
	answers []researchmodels.ResearchAnswer
	claims  []researchmodels.Claim
	err     error
}

func (service *slice28FakeFocusedResearcher) RunQuestions(context.Context, *intakemodels.IntentContract, []researchmodels.ResearchQuestion) ([]researchmodels.ResearchAnswer, error) {
	service.calls++
	return service.answers, service.err
}

func (service *slice28FakeFocusedResearcher) RunResearch(context.Context, *intakemodels.IntentContract) ([]researchmodels.Claim, error) {
	service.calls++
	service.fixture.record("RunFocusedResearch")
	if service.err != nil {
		return nil, service.err
	}
	service.fixture.researchRepository.claims = service.claims
	return service.claims, nil
}

// Fix major 5 + major 3: the production pipeline calls the focused sequential researcher and saves its copied
// quotes as claims marked QuoteCopied.
func TestSlice28FixPipelineUsesFocusedResearcherWhenWired(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.initProject()
	fixture.intentService.intent = pipelineSignedIntent()
	claim := pipelineTestClaim("C1", "")
	claim.Sources = []researchmodels.ClaimSource{{URL: "https://docs.crewai.com/tokens", Quote: "used tokens in token_usage", Retrieved: "2026-12-18", Primary: true, QuoteCopied: true}}
	focused := &slice28FakeFocusedResearcher{fixture: fixture, answers: []researchmodels.ResearchAnswer{{QuestionID: "Q1", Status: "answered", Answer: "tokens in token_usage", URL: "https://docs.crewai.com/tokens", Quote: "used tokens in token_usage", Decides: "block:agent.task.cost"}}, claims: []researchmodels.Claim{claim}}
	dependencies := fixture.dependencies()
	dependencies.FocusedResearcherService = focused
	service := pipeline.NewPipelineService(dependencies, types.PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory})

	err := service.RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("pipeline failed: %v", err)
	}
	if focused.calls == 0 || !pipelineCallsContain(fixture.calls, "RunFocusedResearch") {
		t.Errorf("expected FocusedResearcherService.RunResearch called, calls=%v focused=%d", fixture.calls, focused.calls)
	}
	if len(fixture.quoteVerifierService.claimsSent) == 0 || len(fixture.quoteVerifierService.claimsSent[0]) == 0 ||
		!fixture.quoteVerifierService.claimsSent[0][0].Sources[0].QuoteCopied {
		t.Errorf("expected the copied-quote claim passed to quote verification, got %+v", fixture.quoteVerifierService.claimsSent)
	}
	if strings.Join(fixture.calls, ",") == "" || pipelineCallsContain(fixture.calls, "RunFacets") {
		t.Errorf("expected no legacy six-facet RunFacets when focused researcher is wired, got %v", fixture.calls)
	}
	_ = sharedmodels.PhaseResearch
}
