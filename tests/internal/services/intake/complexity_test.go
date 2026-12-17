package intake_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/intake"
)

func complexityFacts(steps, outside, decisions, aiWork, ownLogic, risk, unclear string) intake.ComplexityFacts {
	return intake.ComplexityFacts{
		Steps: intake.ComplexityFact{Value: steps}, OutsideServices: intake.ComplexityFact{Value: outside},
		Decisions: intake.ComplexityFact{Value: decisions}, AIWork: intake.ComplexityFact{Value: aiWork},
		OwnLogic: intake.ComplexityFact{Value: ownLogic}, Risk: intake.ComplexityFact{Value: risk},
		UnclearWishes: intake.ComplexityFact{Value: unclear},
	}
}

// T6 (S09 tests): the demo facts give 2 points and number 2, 100 times for the same facts.
func TestCalculateComplexityDemoFactsGiveTwoPointsAndNumberTwoAlways(t *testing.T) {
	facts := complexityFacts("5 to 9", "up to 2", "none", "none or one text", "none", "sends only to the user", "one or more")
	for repeat := 0; repeat < 100; repeat++ {
		score := intake.CalculateComplexity(facts)
		if score.Points != 2 || score.Number != 2 || score.SetBy != sharedmodels.ComplexitySetByForge {
			t.Fatalf("repeat %d: expected 2 points, number 2, set_by forge; got %+v", repeat, score)
		}
	}
}

// T6: both sides of every number boundary: 1/2 points, 3/4, 6/7, 9/10.
func TestCalculateComplexityMapsEveryBoundary(t *testing.T) {
	testCases := []struct {
		facts  intake.ComplexityFacts
		points int
		number int
	}{
		{complexityFacts("up to 4", "up to 2", "none", "none or one text", "none", "sends only to the user", "none"), 0, 1},
		{complexityFacts("5 to 9", "up to 2", "none", "none or one text", "none", "sends only to the user", "none"), 1, 1},
		{complexityFacts("10 or more", "up to 2", "none", "none or one text", "none", "sends only to the user", "none"), 2, 2},
		{complexityFacts("10 or more", "3 or 4", "none", "none or one text", "none", "sends only to the user", "none"), 3, 2},
		{complexityFacts("10 or more", "5 or more", "none", "none or one text", "none", "sends only to the user", "none"), 4, 3},
		{complexityFacts("10 or more", "5 or more", "3 or more", "none or one text", "none", "sends only to the user", "none"), 6, 3},
		{complexityFacts("10 or more", "5 or more", "3 or more", "several AI steps or one agent with tools", "none", "sends only to the user", "none"), 7, 4},
		{complexityFacts("10 or more", "5 or more", "3 or more", "agents that work together", "one part", "sends only to the user", "none"), 9, 4},
		{complexityFacts("10 or more", "5 or more", "3 or more", "agents that work together", "one part", "sends only to the user", "one or more"), 10, 5},
	}
	for _, testCase := range testCases {
		score := intake.CalculateComplexity(testCase.facts)
		if score.Points != testCase.points || score.Number != testCase.number {
			t.Errorf("points %d number %d: got points %d number %d", testCase.points, testCase.number, score.Points, score.Number)
		}
	}
}

// T6: unknown counts 1 point; a payment with few steps gives at least 3; approval/retries/logging are not decisions.
func TestCalculateComplexityUnknownRiskAndPayment(t *testing.T) {
	unknownScore := intake.CalculateComplexity(intake.UnknownComplexityFacts())
	if unknownScore.Points != 7 || unknownScore.Number != 4 {
		t.Errorf("all unknown should give 7 points number 4, got %+v", unknownScore)
	}
	payment := intake.CalculateComplexity(complexityFacts("up to 4", "up to 2", "none", "none or one text", "none", "money, deleting or regulated data", "none"))
	if payment.Number < 3 || payment.Points != 2 {
		t.Errorf("payment risk 2 must give at least number 3, got %+v", payment)
	}
	approvalOnly := intake.CalculateComplexity(complexityFacts("up to 4", "up to 2", "approval, retries and logging only", "none or one text", "none", "sends only to the user", "none"))
	if approvalOnly.Points != 0 {
		t.Errorf("approval, retries and logging are not decisions; got %+v", approvalOnly)
	}
}

// T7: each form value needs a quote found word for word in the request or an answer; a number in the answer is ignored.
func TestParseComplexityFormRequiresRealQuotesAndIgnoresModelNumber(t *testing.T) {
	request := "Every hour, read AI news and email me. difficulty 5"
	answers := []string{"use the past year"}
	form := `{"steps":{"value":"10 or more","quote":"wrong words"},"outside_services":{"value":"3 or 4","quote":"three services"},"decisions":{"value":"1 or 2","quote":"approval"},"ai_work":{"value":"several AI steps or one agent with tools","quote":"read AI news"},"own_logic":{"value":"several parts","quote":"custom logic"},"risk":{"value":"sends to others or changes data","quote":"email me"},"number":5,"difficulty":5}`
	facts := intake.ParseComplexityForm([]byte(form), request, answers)
	if facts.Steps.Value != intake.ComplexityFactUnknown || facts.OutsideServices.Value != intake.ComplexityFactUnknown || facts.Decisions.Value != intake.ComplexityFactUnknown || facts.OwnLogic.Value != intake.ComplexityFactUnknown {
		t.Errorf("facts without a real quote must be unknown, got %+v", facts)
	}
	if facts.AIWork.Value != "several AI steps or one agent with tools" || facts.AIWork.Quote != "read AI news" {
		t.Errorf("expected quote from request to be accepted, got %+v", facts.AIWork)
	}
	if facts.Risk.Value != "sends to others or changes data" || facts.Risk.Quote != "email me" {
		t.Errorf("expected quote from request to be accepted, got %+v", facts.Risk)
	}
	// A quote from an answer is accepted too.
	formWithAnswerQuote := `{"steps":{"value":"5 to 9","quote":"use the past year"},"outside_services":{"value":"unknown"},"decisions":{"value":"unknown"},"ai_work":{"value":"none"},"own_logic":{"value":"none"},"risk":{"value":"unknown"},"number":5}`
	answerFacts := intake.ParseComplexityForm([]byte(formWithAnswerQuote), request, answers)
	if answerFacts.Steps.Value != "5 to 9" {
		t.Errorf("expected quote from an answer to be accepted, got %+v", answerFacts.Steps)
	}
	score := intake.CalculateComplexity(answerFacts)
	if score.Number == 5 {
		t.Errorf("a model's number must change nothing, got %+v", score)
	}
}

func TestIntakeSavesCalculatedDifficultyWithReasonsAndIgnoresModelNumber(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	form := `{"steps":{"value":"5 to 9","quote":"every day at 9am"},"outside_services":{"value":"up to 2","quote":"X"},"decisions":{"value":"none","quote":"Post my"},"ai_work":{"value":"none or one text","quote":"Post my"},"own_logic":{"value":"none","quote":"Post my"},"risk":{"value":"sends only to the user","quote":"Post my"},"number":5}`
	harness.core.script("complexity_facts", intakeReply(form))

	_, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	state := loadStoredState(t, harness.memoryStore)
	if state.Difficulty == nil {
		t.Fatalf("expected a saved difficulty in state.json")
	}
	if state.Difficulty.Number != 2 || state.Difficulty.Points != 3 || state.Difficulty.SetBy != sharedmodels.ComplexitySetByForge {
		t.Errorf("expected number 2, points 3, set_by forge; got %+v", state.Difficulty)
	}
	if !strings.Contains(intake.FormatComplexity(state.Difficulty), "Difficulty: 2 of 5") {
		t.Errorf("expected formatted difficulty with reasons, got %q", intake.FormatComplexity(state.Difficulty))
	}
}

func TestIntakeFailedComplexityCallMakesFactsUnknownAndGoesOn(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script("complexity_facts", intakeCoreReply{err: errors.New("helper down")})

	_, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	state := loadStoredState(t, harness.memoryStore)
	if state.Difficulty == nil || state.Difficulty.SetBy != sharedmodels.ComplexitySetByForge {
		t.Fatalf("expected a saved forged score even when the helper failed, got %+v", state.Difficulty)
	}
	for _, reason := range state.Difficulty.Reasons {
		if reason.Fact == intake.ComplexityFactOwnLogic && reason.Value != intake.ComplexityFactUnknown {
			t.Errorf("own logic must be unknown until slice 16, got %+v", reason)
		}
	}
}

func TestIntakeComplexityCallUsesLevelOffAndStartsWithTaskCard(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	_, err := harness.runIntake(intakeTestRequest())
	requireNoError(t, err, "RunIntake")
	calls := harness.core.callsFor("complexity_facts")
	if len(calls) == 0 {
		t.Fatalf("expected complexity facts calls")
	}
	for _, request := range calls {
		if request.ThinkingLevel != "off" {
			t.Errorf("facts form must use thinking off, got %q", request.ThinkingLevel)
		}
		if !strings.HasPrefix(request.Prompt, "TASK: complexity_facts:") || !strings.Contains(request.Prompt, "FRAMEWORK: ") {
			t.Errorf("expected the task card first, got %q", request.Prompt[:min(len(request.Prompt), 200)])
		}
	}
}

func TestSetUserDifficultyNeedsNoNewSignatureAndUserReadsUseNumber(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	_, err := harness.runIntake(intakeTestRequest())
	requireNoError(t, err, "RunIntake")
	before, err := harness.memoryStore.ReadFile("intent.yaml")
	requireNoError(t, err, "reading intent before change")
	if err := intake.SetUserDifficulty(harness.phaseService, 4); err != nil {
		t.Fatalf("SetUserDifficulty: %v", err)
	}
	after, err := harness.memoryStore.ReadFile("intent.yaml")
	requireNoError(t, err, "reading intent after change")
	if !bytes.Equal(before, after) {
		t.Errorf("changing the number must not touch the intent contract")
	}
	state := loadStoredState(t, harness.memoryStore)
	if state.Difficulty == nil || state.Difficulty.Number != 4 || state.Difficulty.SetBy != sharedmodels.ComplexitySetByUser {
		t.Errorf("expected user number 4, got %+v", state.Difficulty)
	}
	if number, ok := intake.ParseUseDifficulty([]string{"use 4"}); !ok || number != 4 {
		t.Errorf("expected Go to read use 4, got %d %v", number, ok)
	}
	if _, ok := intake.ParseUseDifficulty([]string{"maybe"}); ok {
		t.Errorf("a non-command must not change the number")
	}
}

func TestHeadlessIntakeKeepsCalculatedNumber(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	request := requests.IntakeRequest{Goal: intakeTestGoal, UseDefaults: true}
	_, err := harness.service.RunIntake(context.Background(), request, harness.prompter)
	requireNoError(t, err, "RunIntake headless")
	state := loadStoredState(t, harness.memoryStore)
	if state.Difficulty == nil || state.Difficulty.SetBy != sharedmodels.ComplexitySetByForge {
		t.Errorf("headless run must keep the calculated number, got %+v", state.Difficulty)
	}
}

// F5: the complexity facts call uses the interviewer's remaining token budget and adds its tokens to progress.
func TestComplexityFactsCallUsesRemainingBudgetAndCountsItsTokens(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.profiles.profile.TokenBudget = 10000

	_, err := harness.runIntake(intakeTestRequest())
	requireNoError(t, err, "RunIntake")

	const tokensPerCall = 150 // intakeStructuredResult uses 100 input + 50 output tokens
	complexityIndex := -1
	for index, request := range harness.core.requests {
		if intakeTaskOfPrompt(request.Prompt) == "complexity_facts" {
			complexityIndex = index
			break
		}
	}
	if complexityIndex < 0 {
		t.Fatal("expected a complexity_facts call")
	}
	expectedBudget := 10000 - complexityIndex*tokensPerCall
	if got := harness.core.requests[complexityIndex].TokenBudget; got != expectedBudget {
		t.Errorf("complexity TokenBudget = %d, want remaining %d", got, expectedBudget)
	}
	if complexityIndex+1 >= len(harness.core.requests) {
		t.Fatalf("expected an interviewer call after complexity to observe its tokens")
	}
	if got := harness.core.requests[complexityIndex+1].TokenBudget; got != expectedBudget-tokensPerCall {
		t.Errorf("next TokenBudget = %d, want %d after adding complexity usage", got, expectedBudget-tokensPerCall)
	}
}

// F5: cancelling during the complexity facts call returns ErrIntakeCancelled instead of saving and continuing.
func TestComplexityFactsCallReturnsCancellationWithoutContinuing(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	harness.core.cancelOnTask = "complexity_facts"
	harness.core.cancelFunction = cancel

	_, err := harness.service.RunIntake(ctx, intakeTestRequest(), harness.prompter)

	var cancelled *intakeerrors.ErrIntakeCancelled
	if !errors.As(err, &cancelled) {
		t.Fatalf("expected ErrIntakeCancelled, got %v", err)
	}
	if exists, existsErr := harness.memoryStore.FileExists(intakeTestIntentFileName); existsErr != nil || exists {
		t.Errorf("a cancelled complexity call must not finish and save intent.yaml: exists=%v err=%v", exists, existsErr)
	}
	if strings.Contains(harness.logOutput.String(), "difficulty calculated") {
		t.Errorf("a cancelled complexity call must not save the calculated difficulty:\n%s", harness.logOutput.String())
	}
}
