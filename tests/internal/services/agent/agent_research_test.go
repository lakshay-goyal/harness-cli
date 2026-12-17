package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// researchCallLog records, in order, every service call run_research makes and every question it asks.
type researchCallLog struct {
	calls []string
}

// fakeResearchPhaseService records StartPhase; it fails with startError when it is set.
type fakeResearchPhaseService struct {
	types.PhaseService
	log        *researchCallLog
	startError error
}

func (service *fakeResearchPhaseService) StartPhase(sharedmodels.ProjectPhase) error {
	service.log.calls = append(service.log.calls, "StartPhase")
	return service.startError
}

// fakeResearchIntentService returns an empty intent.
type fakeResearchIntentService struct {
	types.IntentService
}

func (service *fakeResearchIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	return &intakemodels.IntentContract{}, nil
}

// fakeResearchFacetService records RunFacets and ResetFacets; each fails with its error when it is set.
type fakeResearchFacetService struct {
	types.ResearchFacetService
	log        *researchCallLog
	runError   error
	resetError error
}

func (service *fakeResearchFacetService) RunFacets(context.Context, *intakemodels.IntentContract) ([]researchmodels.Claim, error) {
	service.log.calls = append(service.log.calls, "RunFacets")
	return nil, service.runError
}

func (service *fakeResearchFacetService) ResetFacets() error {
	service.log.calls = append(service.log.calls, "ResetFacets")
	return service.resetError
}

// fakeResearchQuoteVerifier records the claims it gets and marks judgeErrorClaimIDs with judge_error.
type fakeResearchQuoteVerifier struct {
	types.QuoteVerifierService
	log                *researchCallLog
	receivedClaims     []researchmodels.Claim
	judgeErrorClaimIDs []string
	verifyError        error
}

func (verifier *fakeResearchQuoteVerifier) VerifyClaims(_ context.Context, claims []researchmodels.Claim) ([]researchmodels.Claim, error) {
	verifier.log.calls = append(verifier.log.calls, "VerifyClaims")
	verifier.receivedClaims = claims
	checkedClaims := []researchmodels.Claim{}
	for _, claim := range claims {
		for _, judgeErrorClaimID := range verifier.judgeErrorClaimIDs {
			if claim.ID == judgeErrorClaimID {
				claim.Status = researchmodels.ClaimStatusUnverified
				claim.UncheckedReason = researchmodels.ClaimUncheckedReasonJudgeError
			}
		}
		checkedClaims = append(checkedClaims, claim)
	}
	return checkedClaims, verifier.verifyError
}

// fakeResearchGapService records LoadOrAnalyzeGaps and the refresh flag it got.
type fakeResearchGapService struct {
	types.GapService
	log            *researchCallLog
	refreshFlags   []bool
	analysisError  error
	returnAnalysis types.GapAnalysis
}

func (service *fakeResearchGapService) LoadOrAnalyzeGaps(_ context.Context, refresh bool) (types.GapAnalysis, error) {
	service.log.calls = append(service.log.calls, "LoadOrAnalyzeGaps")
	service.refreshFlags = append(service.refreshFlags, refresh)
	return service.returnAnalysis, service.analysisError
}

// recordingResearchPrompter answers every question with answerValues (or err) and logs "Ask" in the call log.
type recordingResearchPrompter struct {
	log          *researchCallLog
	answerValues []string
	err          error
	questions    []sharedmodels.Question
}

func (prompter *recordingResearchPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.log.calls = append(prompter.log.calls, "Ask")
	prompter.questions = append(prompter.questions, question)
	if prompter.err != nil {
		return sharedmodels.Answer{}, prompter.err
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: prompter.answerValues}, nil
}

// researchFakes are the fakes behind one research toolbox.
type researchFakes struct {
	log      *researchCallLog
	phase    *fakeResearchPhaseService
	facets   *fakeResearchFacetService
	verifier *fakeResearchQuoteVerifier
	gaps     *fakeResearchGapService
}

// newResearchToolbox builds a toolbox whose run_research uses fakes and a real research repository holding claims.
func newResearchToolbox(t *testing.T, claims []researchmodels.Claim) (*agent.Toolbox, researchFakes) {
	t.Helper()
	repository := researchrepositories.NewResearchRepository(storage.NewMemoryFileStore())
	if err := repository.ReplaceClaims(claims); err != nil {
		t.Fatal(err)
	}
	return newResearchToolboxOnRepository(t, repository)
}

// newResearchToolboxOnRepository builds the research toolbox on the given research repository.
func newResearchToolboxOnRepository(t *testing.T, repository types.ResearchRepository) (*agent.Toolbox, researchFakes) {
	t.Helper()
	log := &researchCallLog{}
	fakes := researchFakes{
		log:      log,
		phase:    &fakeResearchPhaseService{log: log},
		facets:   &fakeResearchFacetService{log: log},
		verifier: &fakeResearchQuoteVerifier{log: log},
		gaps:     &fakeResearchGapService{log: log},
	}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		PhaseService:         fakes.phase,
		IntentService:        &fakeResearchIntentService{},
		ResearchFacetService: fakes.facets,
		ResearchRepository:   repository,
		QuoteVerifierService: fakes.verifier,
		GapService:           fakes.gaps,
		SavedAnswerService:   newTestSavedAnswerService(),
		Logger:               testutil.DiscardLogger(),

		FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	return toolbox, fakes
}

// researchClaim is a saved claim with an id and a status.
func researchClaim(claimID string, status string) researchmodels.Claim {
	return researchmodels.Claim{ID: claimID, Facet: "platform", Claim: "claim " + claimID, Level: "should", Status: status,
		Sources: []researchmodels.ClaimSource{{URL: "https://example.com/" + claimID, Quote: "quote " + claimID}}}
}

// verifiedClaims returns count claims that are all verified, so the quote verifier is not called.
func verifiedClaims(count int) []researchmodels.Claim {
	claims := []researchmodels.Claim{}
	for index := 1; index <= count; index++ {
		claims = append(claims, researchClaim("C"+strconv.Itoa(index), researchmodels.ClaimStatusVerified))
	}
	return claims
}

// runResearchTool calls run_research the way the model does.
func runResearchTool(toolbox *agent.Toolbox, arguments string, prompter types.Prompter) types.ToolResult {
	return toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "run_research", Arguments: arguments}, prompter)
}

// S03 T02 (R15, E01, E04): from_scratch asks first; a "no" changes nothing and is not a tool error.
func TestRunResearchFromScratchAsksBeforeWipingAndNoKeepsEverything(t *testing.T) {
	testCases := []struct {
		name          string
		savedClaims   int
		wantClaimText string
	}{
		{name: "three claims saved", savedClaims: 3, wantClaimText: "(3 claims)"},
		{name: "no claims saved yet", savedClaims: 0, wantClaimText: "(0 claims)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox, fakes := newResearchToolbox(t, verifiedClaims(testCase.savedClaims))
			prompter := &recordingResearchPrompter{log: fakes.log, answerValues: []string{sharedmodels.ConfirmAnswerNo}}

			result := runResearchTool(toolbox, `{"from_scratch":true}`, prompter)

			if result.IsError || result.Text != agent.ResearchKeptResult {
				t.Fatalf("result = %+v, want the kept-research text as a normal result", result)
			}
			if strings.Join(fakes.log.calls, ",") != "Ask" {
				t.Fatalf("calls = %v, want only the question (no phase start, wipe or researcher)", fakes.log.calls)
			}
			question := prompter.questions[0]
			if question.ID != "agent.research_from_scratch" || question.Kind != sharedmodels.QuestionKindConfirm {
				t.Errorf("question = %+v, want the agent.research_from_scratch confirm", question)
			}
			if question.Default != sharedmodels.ConfirmAnswerNo || question.Recommended != sharedmodels.ConfirmAnswerNo {
				t.Errorf("default = %q, recommended = %q, want no and no", question.Default, question.Recommended)
			}
			if !strings.Contains(question.Text, testCase.wantClaimText) {
				t.Errorf("question text = %q, want it to hold %q", question.Text, testCase.wantClaimText)
			}
		})
	}
}

// S03 T03 (R15, E02): a "yes" starts the phase, wipes the facets, runs them and refreshes the gap analysis.
func TestRunResearchFromScratchYesWipesThenRuns(t *testing.T) {
	toolbox, fakes := newResearchToolbox(t, verifiedClaims(2))
	prompter := &recordingResearchPrompter{log: fakes.log, answerValues: []string{sharedmodels.ConfirmAnswerYes}}

	result := runResearchTool(toolbox, `{"from_scratch":true}`, prompter)

	if result.IsError {
		t.Fatalf("result = %+v, want success", result)
	}
	wantCalls := "Ask,StartPhase,ResetFacets,RunFacets,LoadOrAnalyzeGaps"
	if strings.Join(fakes.log.calls, ",") != wantCalls {
		t.Fatalf("calls = %v, want %s", fakes.log.calls, wantCalls)
	}
	if len(fakes.gaps.refreshFlags) != 1 || !fakes.gaps.refreshFlags[0] {
		t.Fatalf("refresh flags = %v, want [true]", fakes.gaps.refreshFlags)
	}
}

// S03 T04 (R15, E03): when the question cannot be asked, nothing is wiped and the prompter's error is a tool error.
func TestRunResearchFromScratchWithClosedInputWipesNothing(t *testing.T) {
	toolbox, fakes := newResearchToolbox(t, verifiedClaims(2))
	inputClosed := sharederrors.NewErrPromptInputClosed("agent.research_from_scratch")
	prompter := &recordingResearchPrompter{log: fakes.log, err: inputClosed}

	result := runResearchTool(toolbox, `{"from_scratch":true}`, prompter)

	if !result.IsError || result.Text != "error: "+inputClosed.Error() {
		t.Fatalf("result = %+v, want the prompter's error as a tool error", result)
	}
	if strings.Join(fakes.log.calls, ",") != "Ask" {
		t.Fatalf("calls = %v, want only the question", fakes.log.calls)
	}
}

// S03 T05 (R15): the schema says from_scratch is only for the person, and never to recover from a failure.
func TestRunResearchSchemaSaysFromScratchIsOnlyForThePerson(t *testing.T) {
	toolbox, _ := newResearchToolbox(t, nil)
	schema := ""

	for _, definition := range toolbox.Definitions() {
		if definition.Function.Name == "run_research" {
			schema = string(definition.Function.Parameters)
		}
	}

	for _, phrase := range []string{"only when the person asked", "Never use it to recover from a failure"} {
		if !strings.Contains(schema, phrase) {
			t.Errorf("run_research schema = %s, want it to hold %q", schema, phrase)
		}
	}
}

// S03 T06 (R16, E05): a retry without from_scratch runs the facets, never wipes them, and does not refresh the gaps.
func TestRunResearchRetryNeverResetsTheFacets(t *testing.T) {
	toolbox, fakes := newResearchToolbox(t, verifiedClaims(2))
	prompter := &recordingResearchPrompter{log: fakes.log}

	result := runResearchTool(toolbox, `{}`, prompter)

	if result.IsError {
		t.Fatalf("result = %+v, want success", result)
	}
	if strings.Join(fakes.log.calls, ",") != "StartPhase,RunFacets,LoadOrAnalyzeGaps" {
		t.Fatalf("calls = %v, want StartPhase, RunFacets, LoadOrAnalyzeGaps (no question, no ResetFacets)", fakes.log.calls)
	}
	if len(fakes.gaps.refreshFlags) != 1 || fakes.gaps.refreshFlags[0] {
		t.Fatalf("refresh flags = %v, want [false]", fakes.gaps.refreshFlags)
	}
}

// S03 T07 (R06, E06, E07): only claims with no status or status unverified go to the quote verifier.
func TestRunResearchSendsOnlyUncheckedClaimsToTheVerifier(t *testing.T) {
	testCases := []struct {
		name            string
		claims          []researchmodels.Claim
		wantVerifiedIDs string // empty: the verifier is not called
	}{
		{
			name: "mixed statuses",
			claims: []researchmodels.Claim{
				researchClaim("C1", researchmodels.ClaimStatusVerified), researchClaim("C2", researchmodels.ClaimStatusVerified),
				researchClaim("C3", researchmodels.ClaimStatusRejected), researchClaim("C4", researchmodels.ClaimStatusUnverified),
				researchClaim("C5", researchmodels.ClaimStatusUnverified), researchClaim("C6", ""),
			},
			wantVerifiedIDs: "C4,C5,C6",
		},
		{
			name:            "nothing left to check",
			claims:          []researchmodels.Claim{researchClaim("C1", researchmodels.ClaimStatusVerified), researchClaim("C2", researchmodels.ClaimStatusRejected)},
			wantVerifiedIDs: "",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox, fakes := newResearchToolbox(t, testCase.claims)

			result := runResearchTool(toolbox, `{}`, &recordingResearchPrompter{log: fakes.log})

			if result.IsError {
				t.Fatalf("result = %+v, want success", result)
			}
			receivedIDs := []string{}
			for _, claim := range fakes.verifier.receivedClaims {
				receivedIDs = append(receivedIDs, claim.ID)
			}
			if strings.Join(receivedIDs, ",") != testCase.wantVerifiedIDs {
				t.Errorf("verifier got %v, want %q", receivedIDs, testCase.wantVerifiedIDs)
			}
			verifierCalled := strings.Contains(strings.Join(fakes.log.calls, ","), "VerifyClaims")
			if verifierCalled != (testCase.wantVerifiedIDs != "") {
				t.Errorf("calls = %v, verifier called = %v", fakes.log.calls, verifierCalled)
			}
			if fakes.log.calls[len(fakes.log.calls)-1] != "LoadOrAnalyzeGaps" {
				t.Errorf("calls = %v, want the gap analysis last", fakes.log.calls)
			}
		})
	}
}

// researchStepFailureCase is one failing step of run_research and what its error must say.
type researchStepFailureCase struct {
	name             string
	facetsError      error
	verifyError      error
	gapError         error
	wantFacetsDone   bool
	wantClaimsSaved  int
	wantFailedStep   string
	wantAdvice       string
	wantExitCode     int
	wantTextContains []string
}

// researchStepFailureCases are the rows of T08 (and T09, T10, T11). Each project has 4 saved claims, 2 unchecked.
func researchStepFailureCases() []researchStepFailureCase {
	networkStop := researcherrors.NewErrQuoteVerificationAborted("5 page fetches failed with a network error and none succeeded", errors.New("dial tcp: no route to host"))
	return []researchStepFailureCase{
		{
			name: "network down", verifyError: networkStop,
			wantFacetsDone: true, wantClaimsSaved: 4, wantFailedStep: "quote check", wantAdvice: agent.QuoteCheckStoppedAdvice,
			wantExitCode:     sharederrors.ExitCodeDependencyUnavailable,
			wantTextContains: []string{"network error", "facets are done", "4 claims are saved"},
		},
		{
			name: "quote check cancelled", verifyError: researcherrors.NewErrQuoteVerificationCancelled(context.Canceled),
			wantFacetsDone: true, wantClaimsSaved: 4, wantFailedStep: "quote check", wantAdvice: agent.RetryWithoutFromScratchAdvice,
			wantExitCode: sharederrors.ExitCodeCancelled,
		},
		{
			name: "judge could not check", gapError: researcherrors.NewErrNoVerifiedClaimsAfterJudgeFailures(4),
			wantFacetsDone: true, wantClaimsSaved: 4, wantFailedStep: "gap analysis", wantAdvice: agent.JudgeFailedAdvice,
			wantExitCode:     sharederrors.ExitCodeBlocked,
			wantTextContains: []string{"judge could not check the claims"},
		},
		{
			name: "no verified claim and no judge failure", gapError: researcherrors.NewErrNoVerifiedClaims(),
			wantFacetsDone: true, wantClaimsSaved: 4, wantFailedStep: "gap analysis", wantAdvice: agent.NoVerifiedClaimsAdvice,
			wantExitCode: sharederrors.ExitCodeBlocked,
		},
		{
			name: "gap analysis failed otherwise", gapError: researcherrors.NewErrGapAnalysisFailed("the researcher stopped", nil),
			wantFacetsDone: true, wantClaimsSaved: 4, wantFailedStep: "gap analysis", wantAdvice: agent.RetryWithoutFromScratchAdvice,
			wantExitCode: sharederrors.ExitCodeInternalError,
		},
		{
			name: "facets failed", facetsError: errors.New("researcher crashed"),
			wantFacetsDone: false, wantClaimsSaved: 0, wantFailedStep: "research facets", wantAdvice: agent.RetryFacetsAdvice,
			wantExitCode:     sharederrors.ExitCodeInternalError,
			wantTextContains: []string{"the research facets failed: researcher crashed"},
		},
	}
}

// runFailingResearch runs run_research with the failure of one case and returns its error and the fakes.
func runFailingResearch(t *testing.T, testCase researchStepFailureCase) (researchFakes, error) {
	t.Helper()
	claims := []researchmodels.Claim{
		researchClaim("C1", researchmodels.ClaimStatusVerified), researchClaim("C2", researchmodels.ClaimStatusRejected),
		researchClaim("C3", researchmodels.ClaimStatusUnverified), researchClaim("C4", ""),
	}
	toolbox, fakes := newResearchToolbox(t, claims)
	fakes.facets.runError = testCase.facetsError
	fakes.verifier.verifyError = testCase.verifyError
	fakes.gaps.analysisError = testCase.gapError
	_, err := toolbox.RunResearch(context.Background(), json.RawMessage(`{}`), &recordingResearchPrompter{log: fakes.log})
	return fakes, err
}

// S03 T08, T10, T11 (R08, R10, R13, E08–E12): the error names the failed step, what is done and keeps the cause's exit code.
func TestRunResearchNamesTheStepThatFailed(t *testing.T) {
	for _, testCase := range researchStepFailureCases() {
		t.Run(testCase.name, func(t *testing.T) {
			fakes, err := runFailingResearch(t, testCase)

			var stepFailed *agenterrors.ErrResearchStepFailed
			if !errors.As(err, &stepFailed) {
				t.Fatalf("error = %v (%T), want ErrResearchStepFailed", err, err)
			}
			if stepFailed.FailedStep != testCase.wantFailedStep || stepFailed.FacetsDone != testCase.wantFacetsDone || stepFailed.ClaimsSaved != testCase.wantClaimsSaved {
				t.Errorf("step = %q, facets done = %v, claims saved = %d; want %q, %v, %d", stepFailed.FailedStep,
					stepFailed.FacetsDone, stepFailed.ClaimsSaved, testCase.wantFailedStep, testCase.wantFacetsDone, testCase.wantClaimsSaved)
			}
			if stepFailed.Advice != testCase.wantAdvice {
				t.Errorf("advice = %q, want %q", stepFailed.Advice, testCase.wantAdvice)
			}
			if sharederrors.ExitCodeFor(err) != testCase.wantExitCode {
				t.Errorf("exit code = %d, want %d", sharederrors.ExitCodeFor(err), testCase.wantExitCode)
			}
			for _, wantText := range testCase.wantTextContains {
				if !strings.Contains(err.Error(), wantText) {
					t.Errorf("error text = %q, want it to hold %q", err.Error(), wantText)
				}
			}
			if testCase.facetsError != nil && strings.Join(fakes.log.calls, ",") != "StartPhase,RunFacets" {
				t.Errorf("calls = %v, want no quote check and no gap analysis after the facets failed", fakes.log.calls)
			}
		})
	}
}

// S03 T09 (R14, E14): no failure advice tells the agent to use from_scratch or to start over.
func TestRunResearchFailureAdviceNeverTellsTheAgentToUseFromScratch(t *testing.T) {
	for _, testCase := range researchStepFailureCases() {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := runFailingResearch(t, testCase)

			var stepFailed *agenterrors.ErrResearchStepFailed
			if !errors.As(err, &stepFailed) {
				t.Fatalf("error = %v, want ErrResearchStepFailed", err)
			}
			advice := stepFailed.Advice
			withoutAllowedPhrases := strings.ReplaceAll(strings.ReplaceAll(advice, "without from_scratch", ""), "Never use from_scratch", "")
			if strings.Contains(withoutAllowedPhrases, "from_scratch") {
				t.Errorf("advice %q tells the agent to use from_scratch", advice)
			}
			if advice == agent.NoVerifiedClaimsAdvice {
				if !strings.Contains(advice, "Tell the person") {
					t.Errorf("advice %q does not tell the agent to ask the person", advice)
				}
				return
			}
			if !strings.Contains(advice, "without from_scratch") {
				t.Errorf("advice %q does not say to retry without from_scratch", advice)
			}
		})
	}
}

// S03 T12 (R09, R11, E13): with claims the judge could not check, the gap analysis still runs and the output counts them.
func TestRunResearchReturnsCountsAndTheGapAnalysis(t *testing.T) {
	claims := []researchmodels.Claim{
		researchClaim("C1", researchmodels.ClaimStatusVerified), researchClaim("C2", researchmodels.ClaimStatusUnverified),
		researchClaim("C3", ""),
	}
	toolbox, fakes := newResearchToolbox(t, claims)
	fakes.verifier.judgeErrorClaimIDs = []string{"C2", "C3"}
	fakes.gaps.returnAnalysis = types.GapAnalysis{Analyzed: true}

	result := runResearchTool(toolbox, `{}`, &recordingResearchPrompter{log: fakes.log})

	if result.IsError {
		t.Fatalf("result = %+v, want success", result)
	}
	var output struct {
		FacetsDone                  bool            `json:"facets_done"`
		ClaimsSaved                 int             `json:"claims_saved"`
		ClaimsTheJudgeCouldNotCheck int             `json:"claims_the_judge_could_not_check"`
		GapAnalysis                 json.RawMessage `json:"gap_analysis"`
		Next                        string          `json:"next"`
	}
	if err := json.Unmarshal([]byte(result.Text), &output); err != nil {
		t.Fatalf("result is not JSON: %v\n%s", err, result.Text)
	}
	if !output.FacetsDone || output.ClaimsSaved != 3 || output.ClaimsTheJudgeCouldNotCheck != 2 || output.Next != agent.ResearchDoneNext {
		t.Errorf("output = %+v, want facets done, 3 saved, 2 the judge could not check, next = %q", output, agent.ResearchDoneNext)
	}
	if !strings.Contains(string(output.GapAnalysis), `"Analyzed": true`) {
		t.Errorf("gap_analysis = %s, want the gap service's analysis", output.GapAnalysis)
	}
	// A long analysis is cut at maxToolResultLength, so the counts and next must come before it (edge X03).
	if strings.Index(result.Text, `"next"`) > strings.Index(result.Text, `"gap_analysis"`) {
		t.Errorf("result = %s, want next before gap_analysis", result.Text)
	}
}

// S03 T14 (R15, edge X10): arguments that are not the expected JSON are a tool error; nothing is asked or run.
func TestRunResearchWithBadArgumentsAsksAndRunsNothing(t *testing.T) {
	toolbox, fakes := newResearchToolbox(t, verifiedClaims(2))
	prompter := &recordingResearchPrompter{log: fakes.log, answerValues: []string{sharedmodels.ConfirmAnswerYes}}

	result := runResearchTool(toolbox, `{"from_scratch":"true"}`, prompter)

	if !result.IsError || !strings.Contains(result.Text, "the arguments of run_research are not valid") {
		t.Fatalf("result = %+v, want the invalid-arguments tool error", result)
	}
	if len(fakes.log.calls) != 0 {
		t.Fatalf("calls = %v, want no question and no service call", fakes.log.calls)
	}
}

// S03 review F01 (spec D10, D1738): errors before the first research step come back as they are, and stop what follows.
func TestRunResearchReturnsErrorsBeforeTheFirstStepBare(t *testing.T) {
	phaseNotReady := sharederrors.NewErrInvalidInput("phase", "intake has not passed")
	resetFailed := errors.New("facets.json could not be deleted")
	testCases := []struct {
		name          string
		failingClaims bool
		startError    error
		resetError    error
		wantCause     error
		wantCalls     string
	}{
		{name: "the claim count cannot be read", failingClaims: true, wantCause: testutil.ErrDiskFull, wantCalls: ""},
		{name: "the phase cannot start", startError: phaseNotReady, wantCause: phaseNotReady, wantCalls: "Ask,StartPhase"},
		{name: "the wipe fails", resetError: resetFailed, wantCause: resetFailed, wantCalls: "Ask,StartPhase,ResetFacets"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox, fakes := newResearchToolbox(t, verifiedClaims(2))
			if testCase.failingClaims {
				toolbox, fakes = newResearchToolboxOnRepository(t, researchrepositories.NewResearchRepository(testutil.FailingFileStore{}))
			}
			fakes.phase.startError = testCase.startError
			fakes.facets.resetError = testCase.resetError
			prompter := &recordingResearchPrompter{log: fakes.log, answerValues: []string{sharedmodels.ConfirmAnswerYes}}

			_, err := toolbox.RunResearch(context.Background(), json.RawMessage(`{"from_scratch":true}`), prompter)

			var stepFailed *agenterrors.ErrResearchStepFailed
			if errors.As(err, &stepFailed) || !errors.Is(err, testCase.wantCause) {
				t.Fatalf("error = %v (%T), want the bare cause %v", err, err, testCase.wantCause)
			}
			if strings.Join(fakes.log.calls, ",") != testCase.wantCalls {
				t.Fatalf("calls = %v, want %q", fakes.log.calls, testCase.wantCalls)
			}
		})
	}
}

// CurrentState returns the default state for this test phase service.
func (service *fakeResearchPhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	return &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Phase: sharedmodels.PhaseVerify}, nil
}
