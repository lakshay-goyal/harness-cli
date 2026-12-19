package design_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/testutil"
)

// designSingleActionQuestionID is the id of the question a one-variant design asks first.
const designSingleActionQuestionID = "design.single_variant"

// designSingleChangeQuestionID is the id of the question that asks what to change.
const designSingleChangeQuestionID = "design.change_variant"

// saveIntentWithAutonomy replaces the harness intent with one at the given approval level.
func saveIntentWithAutonomy(t *testing.T, harness *designTestHarness, autonomy intakemodels.AutonomyLevel, canaryRuns int) {
	t.Helper()

	intent := testutil.NewXPostingIntent()
	intent.Autonomy = autonomy
	intent.CanaryRuns = canaryRuns
	requireNoError(t, intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent), "arrange intent")
}

// T1: count 1..3 is accepted; 0, 4 and negative counts are ErrInvalidInput "variants" before any phase call.
func TestProposeVariantsAcceptsOneToThreeVariants(t *testing.T) {
	for _, count := range []int{1, 2, 3} {
		t.Run("count", func(t *testing.T) {
			harness := newDesignTestHarness(t)

			variants, err := harness.newService().ProposeVariants(context.Background(), count)

			requireNoError(t, err, "ProposeVariants")
			if len(variants) != count {
				t.Fatalf("expected %d variants, got %d", count, len(variants))
			}
			if count == 1 && variants[0].Record.Letter != designmodels.VariantLetterA {
				t.Errorf("expected the one variant to be a, got %q", variants[0].Record.Letter)
			}
		})
	}
	for _, count := range []int{0, 4, -1} {
		t.Run("refused", func(t *testing.T) {
			harness := newDesignTestHarness(t)

			_, err := harness.newService().ProposeVariants(context.Background(), count)

			_ = requireInvalidInputField(t, err, "variants")
			if len(harness.callOrder) != 0 || len(harness.coreAdapter.requests) != 0 {
				t.Errorf("expected no phase or core call for count %d, got %q and %d requests", count, harness.callOrder, len(harness.coreAdapter.requests))
			}
		})
	}
}

// T1: the one-variant style is "simplest".
func TestOneVariantUsesTheSimplestStyle(t *testing.T) {
	harness := newDesignTestHarness(t)

	variants, err := harness.newService().ProposeVariants(context.Background(), 1)

	requireNoError(t, err, "ProposeVariants")
	if variants[0].Record.Style != designmodels.VariantStyleSimplest {
		t.Errorf("expected style %q, got %q", designmodels.VariantStyleSimplest, variants[0].Record.Style)
	}
	if len(harness.coreAdapter.requestsWithKey(designmodels.VariantLetterB)) != 0 {
		t.Errorf("expected no b proposal for one variant")
	}
}

// T2: with one variant there is no pick question; accept picks it and records the user gate.
func TestRunDesignOneVariantAcceptPicksItWithoutAPickQuestion(t *testing.T) {
	harness := newDesignTestHarness(t)
	prompter := &designScriptedPrompter{answers: []string{"accept"}}

	outcome, err := harness.newService().RunDesign(context.Background(), 1, prompter)

	requireNoError(t, err, "RunDesign")
	if len(prompter.questions) != 1 {
		t.Fatalf("expected one question, got %d", len(prompter.questions))
	}
	question := prompter.questions[0]
	if question.ID != designSingleActionQuestionID || question.Kind != sharedmodels.QuestionKindSingleChoice {
		t.Errorf("unexpected question %+v", question)
	}
	values := []string{}
	for _, option := range question.Options {
		values = append(values, option.Value)
	}
	if !reflect.DeepEqual(values, []string{"accept", "change", "alternatives"}) {
		t.Errorf("expected accept, change and alternatives, got %v", values)
	}
	if outcome.Picked != designmodels.VariantLetterA || len(outcome.Variants) != 1 || outcome.Recommended != designmodels.VariantLetterA {
		t.Errorf("expected variant a picked, got %+v", outcome)
	}
	if len(harness.phaseService.gates) != 1 || harness.phaseService.gates[0].Gate != sharedmodels.GateVariantPicked {
		t.Errorf("expected the variant_picked gate, got %+v", harness.phaseService.gates)
	}
	if harness.specHashAt(t, "spec.yaml") != harness.specHashAt(t, "variants/a/spec.yaml") {
		t.Errorf("expected spec.yaml to be variant a's spec")
	}
}

// T2: show alternatives proposes two more variants (total 3) and asks the pick question.
func TestRunDesignOneVariantShowAlternativesAddsTwoMoreAndAsksThePickQuestion(t *testing.T) {
	harness := newDesignTestHarness(t)
	prompter := &designScriptedPrompter{answers: []string{"alternatives", designmodels.VariantLetterB}}

	outcome, err := harness.newService().RunDesign(context.Background(), 1, prompter)

	requireNoError(t, err, "RunDesign")
	if len(prompter.questions) != 2 {
		t.Fatalf("expected action and pick questions, got %d", len(prompter.questions))
	}
	if prompter.questions[1].ID != designTestPickQuestionID {
		t.Errorf("expected the pick question second, got %q", prompter.questions[1].ID)
	}
	letters := []string{}
	for _, variant := range outcome.Variants {
		letters = append(letters, variant.Record.Letter)
	}
	if strings.Join(letters, ",") != "a,b,c" {
		t.Errorf("expected variants a,b,c, got %v", letters)
	}
	if len(harness.coreAdapter.requestsWithKey("b")) != 1 || len(harness.coreAdapter.requestsWithKey("c")) != 1 {
		t.Errorf("expected one proposal run each for b and c, got %q", harness.coreAdapter.callOrder)
	}
	if outcome.Picked != designmodels.VariantLetterB {
		t.Errorf("expected b picked, got %q", outcome.Picked)
	}
}

// T2: change something asks once, re-runs the design once with the change, then accepts.
func TestRunDesignOneVariantChangeAsksOnceAndRerunsDesign(t *testing.T) {
	harness := newDesignTestHarness(t)
	prompter := &designScriptedPrompter{answers: []string{"change", "send a summary email too", "accept"}}

	outcome, err := harness.newService().RunDesign(context.Background(), 1, prompter)

	requireNoError(t, err, "RunDesign")
	if len(prompter.questions) != 3 {
		t.Fatalf("expected action, change and action questions, got %d", len(prompter.questions))
	}
	if prompter.questions[1].ID != designSingleChangeQuestionID || prompter.questions[1].Kind != sharedmodels.QuestionKindFreeText {
		t.Errorf("expected the free-text change question second, got %+v", prompter.questions[1])
	}
	if len(harness.coreAdapter.requestsWithKey(designmodels.VariantLetterA)) != 2 {
		t.Errorf("expected variant a proposed twice (before and after the change), got %d", len(harness.coreAdapter.requestsWithKey(designmodels.VariantLetterA)))
	}
	contextRequests := harness.coreAdapter.requestsWithKey("context")
	if len(contextRequests) != 2 || !strings.Contains(contextRequests[1].Prompt, "send a summary email too") {
		t.Errorf("expected the change in the second context prompt, got %d requests", len(contextRequests))
	}
	if outcome.Picked != designmodels.VariantLetterA || len(outcome.Variants) != 1 {
		t.Errorf("expected a picked after the change, got %+v", outcome)
	}
	if !strings.Contains(contextRequests[1].Prompt, designChangeInstructionLine+"\n") {
		t.Errorf("expected the fixed change instruction in the second context prompt:\n%s", contextRequests[1].Prompt)
	}
}

// designChangeInstructionLine is the fixed context line that tells the architect to apply change_request.
const designChangeInstructionLine = "Apply change_request to the design and keep every other requirement, quoted data unchanged."

// M4: prompt failures on the single-variant questions come back unchanged, keep the variant and leave the phase running.
func TestRunDesignOneVariantPromptFailuresKeepVariantAndPhase(t *testing.T) {
	promptError := sharederrors.NewErrPromptInputClosed(designSingleActionQuestionID)
	testCases := []struct {
		name            string
		prompter        *designScriptedPrompter
		expectedError   error
		expectedAskedID string
	}{
		{name: "action question", prompter: &designScriptedPrompter{err: promptError}, expectedError: promptError, expectedAskedID: designSingleActionQuestionID},
		{name: "change question", prompter: &designScriptedPrompter{answers: []string{"change"}, errorQuestionID: designSingleChangeQuestionID, errorFor: promptError}, expectedError: promptError, expectedAskedID: designSingleChangeQuestionID},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)

			outcome, err := harness.newService().RunDesign(context.Background(), 1, testCase.prompter)

			if !errors.Is(err, testCase.expectedError) {
				t.Fatalf("expected %v, got %v", testCase.expectedError, err)
			}
			if len(testCase.prompter.questions) == 0 || testCase.prompter.questions[len(testCase.prompter.questions)-1].ID != testCase.expectedAskedID {
				t.Errorf("expected the last question %q, got %+v", testCase.expectedAskedID, testCase.prompter.questions)
			}
			if outcome.Picked != "" || len(outcome.Variants) != 1 {
				t.Errorf("expected the old outcome unpicked with one variant, got %+v", outcome)
			}
			if !harness.fileExists(t, "variants/a/variant.json") || harness.fileExists(t, "spec.yaml") || len(harness.phaseService.gates) != 0 {
				t.Errorf("expected variant a kept, no spec.yaml and no gate")
			}
			designRequireNotBlocked(t, harness.phaseService)
		})
	}
}

// M4: an invalid single-action answer is ErrInvalidInput and writes nothing.
func TestRunDesignOneVariantRejectsAnInvalidActionAnswer(t *testing.T) {
	harness := newDesignTestHarness(t)
	prompter := &designScriptedPrompter{answers: []string{"maybe"}}

	outcome, err := harness.newService().RunDesign(context.Background(), 1, prompter)

	_ = requireInvalidInputField(t, err, "decision")
	if outcome.Picked != "" || len(outcome.Variants) != 1 || !harness.fileExists(t, "variants/a/variant.json") {
		t.Errorf("expected variant a kept and not picked, got %+v", outcome)
	}
	if len(harness.phaseService.gates) != 0 || harness.fileExists(t, "spec.yaml") {
		t.Errorf("expected no gate and no spec.yaml")
	}
	designRequireNotBlocked(t, harness.phaseService)
}

// M4: alternatives whose proposal fails keep variant a and leave no partial b/c or blocked phase.
func TestRunDesignOneVariantAlternativesFailureKeepsOldVariantAndPhase(t *testing.T) {
	harness := newDesignTestHarness(t)
	coreError := sharederrors.NewErrCoreUpstream("overloaded")
	harness.coreAdapter.replies[designmodels.VariantLetterB] = []designCoreReply{{err: coreError}}
	prompter := &designScriptedPrompter{answers: []string{"alternatives"}}

	outcome, err := harness.newService().RunDesign(context.Background(), 1, prompter)

	if !errors.Is(err, coreError) {
		t.Fatalf("expected the core error, got %v", err)
	}
	if len(outcome.Variants) != 1 || outcome.Variants[0].Record.Letter != designmodels.VariantLetterA || outcome.Picked != "" {
		t.Errorf("expected outcome with only the old variant a, got %+v", outcome)
	}
	for _, letter := range []string{"a"} {
		for _, fileName := range designVariantFileNames() {
			if !harness.fileExists(t, "variants/"+letter+"/"+fileName) {
				t.Errorf("expected variants/%s/%s to stay", letter, fileName)
			}
		}
	}
	for _, letter := range []string{"b", "c"} {
		if harness.fileExists(t, "variants/"+letter+"/variant.json") || harness.fileExists(t, "variants/"+letter+"/spec.yaml") {
			t.Errorf("expected no partial variant %s", letter)
		}
	}
	if len(harness.phaseService.gates) != 0 || harness.fileExists(t, "spec.yaml") {
		t.Errorf("expected no gate and no spec.yaml")
	}
	designRequireNotBlocked(t, harness.phaseService)
}

// M2: change failures at context or proposal restore all five files of variant a and leave the phase running.
func TestRunDesignOneVariantChangeFailureRestoresOldVariantAndPhase(t *testing.T) {
	proposalA := designTestValidProposalJSON(t, designmodels.VariantLetterA)
	failure := errors.New("architect unavailable")
	testCases := []struct {
		name    string
		arrange func(harness *designTestHarness)
	}{
		{name: "context run", arrange: func(harness *designTestHarness) {
			harness.coreAdapter.replies["context"] = []designCoreReply{{}, {err: failure}}
		}},
		{name: "proposal", arrange: func(harness *designTestHarness) {
			harness.coreAdapter.replies[designmodels.VariantLetterA] = []designCoreReply{{structuredOutput: proposalA}, {err: failure}}
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			if testCase.name == "proposal" {
				harness.coreAdapter.replies[designmodels.VariantLetterA] = []designCoreReply{{structuredOutput: proposalA}, {err: failure}}
			}
			testCase.arrange(harness)
			prompter := &designScriptedPrompter{answers: []string{"change", "add a short summary", "accept"}}

			outcome, err := harness.newService().RunDesign(context.Background(), 1, prompter)

			if !errors.Is(err, failure) {
				t.Fatalf("expected %v, got %v", failure, err)
			}
			if len(outcome.Variants) != 1 || outcome.Variants[0].Record.Letter != designmodels.VariantLetterA || outcome.Picked != "" {
				t.Errorf("expected the old outcome with variant a unpicked, got %+v", outcome)
			}
			for _, fileName := range designVariantFileNames() {
				if !harness.fileExists(t, "variants/a/"+fileName) {
					t.Errorf("expected variants/a/%s restored", fileName)
				}
			}
			record, recordError := harness.variantRepository().FindVariantRecord(designmodels.VariantLetterA)
			requireNoError(t, recordError, "FindVariantRecord")
			if record.SpecHash != harness.specHashAt(t, "variants/a/spec.yaml") || record.Title != "Variant a "+designTestTitleMarker {
				t.Errorf("expected the old variant a restored, got %+v", record)
			}
			if len(harness.phaseService.gates) != 0 || harness.fileExists(t, "spec.yaml") {
				t.Errorf("expected no gate and no spec.yaml")
			}
			designRequireNotBlocked(t, harness.phaseService)
		})
	}
}

// M2: a blank change is refused before any model call and keeps variant a and the phase.
func TestRunDesignOneVariantChangeRejectsBlankChangeBeforeModelCall(t *testing.T) {
	harness := newDesignTestHarness(t)
	prompter := &designScriptedPrompter{answers: []string{"change", "   "}}

	outcome, err := harness.newService().RunDesign(context.Background(), 1, prompter)

	_ = requireInvalidInputField(t, err, "change")
	if outcome.Picked != "" || len(outcome.Variants) != 1 || !harness.fileExists(t, "variants/a/variant.json") {
		t.Errorf("expected variant a kept and not picked, got %+v", outcome)
	}
	if len(harness.coreAdapter.requestsWithKey("context")) != 1 || len(harness.coreAdapter.requestsWithKey("a")) != 1 {
		t.Errorf("expected no second model call for a blank change, got context %d and a %d",
			len(harness.coreAdapter.requestsWithKey("context")), len(harness.coreAdapter.requestsWithKey("a")))
	}
	if len(harness.phaseService.gates) != 0 || harness.fileExists(t, "spec.yaml") {
		t.Errorf("expected no gate and no spec.yaml")
	}
	designRequireNotBlocked(t, harness.phaseService)
}

// T3: every variant prompt carries the exact approval line of the signed level.
func TestVariantPromptsCarryTheSignedApprovalLine(t *testing.T) {
	testCases := []struct {
		name       string
		autonomy   intakemodels.AutonomyLevel
		canaryRuns int
		expected   string
	}{
		{name: "L0", autonomy: intakemodels.AutonomyDraftOnly, expected: "No external write. Save drafts only."},
		{name: "L1", autonomy: intakemodels.AutonomyApproveEach, expected: "A person approves every external write, every run. Never auto-approve."},
		{name: "L2", autonomy: intakemodels.AutonomyApproveFirstRuns, canaryRuns: 5, expected: "A person approves the first 5 runs. Later runs are automatic and watched."},
		{name: "L3", autonomy: intakemodels.AutonomyAutomatic, expected: "External writes are automatic, with checks and an off switch."},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			saveIntentWithAutonomy(t, harness, testCase.autonomy, testCase.canaryRuns)
			if testCase.autonomy == intakemodels.AutonomyAutomatic {
				harness.coreAdapter.replies["context"] = []designCoreReply{{structuredOutput: `{"blocks":[{"id":"read_news","block":"feed.read"}],"plan":[{"step":"schedule","serves":["R1"],"because":"posts the content calendar as signed"},{"step":"draft","serves":["R1","R3"],"because":"drafts match the brand voice"},{"step":"dedupe","serves":["R2"],"because":"no row is posted twice"}],"conflicts":[],"missing":[]}`}}
			}

			_, err := harness.newService().ProposeVariants(context.Background(), 3)

			requireNoError(t, err, "ProposeVariants")
			for _, letter := range []string{"a", "b", "c"} {
				requests := harness.coreAdapter.requestsWithKey(letter)
				if len(requests) != 1 {
					t.Fatalf("expected one request for %s, got %d", letter, len(requests))
				}
				if !strings.Contains(requests[0].Prompt, testCase.expected+"\n") {
					t.Errorf("expected the approval line %q in %s's prompt:\n%s", testCase.expected, letter, requests[0].Prompt)
				}
				for _, old := range []string{
					"Draft only. A human approves every external write before it happens. Use the fewest moving parts.",
					"A human approves the first runs (a canary). After enough approved runs, external writes are automatic and watched by monitors.",
					"External writes are fully automatic, guarded by checks and monitors, with no routine human approval.",
				} {
					if strings.Contains(requests[0].Prompt, old) {
						t.Errorf("expected no old fixed style line %q in the prompt", old)
					}
				}
			}
		})
	}
}

// T3: several variants vary simplest, cheapest and most careful with errors.
func TestSeveralVariantsVaryTheDesignGoal(t *testing.T) {
	harness := newDesignTestHarness(t)

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	requireNoError(t, err, "ProposeVariants")
	expectedByLetter := map[string]string{
		"a": "simplest",
		"b": "cheapest to run",
		"c": "most careful with errors",
	}
	for letter, phrase := range expectedByLetter {
		requests := harness.coreAdapter.requestsWithKey(letter)
		if len(requests) != 1 || !strings.Contains(requests[0].Prompt, phrase) {
			t.Errorf("expected %q in %s's prompt, got %+v", phrase, letter, requests)
		}
	}
}

// T4: the outcome carries the framework and the kept approval rule for the output.
func TestRunDesignOutcomeCarriesFrameworkAndApprovalRule(t *testing.T) {
	harness := newDesignTestHarness(t)

	outcome, err := harness.newService().RunDesign(context.Background(), 1, nil)

	requireNoError(t, err, "RunDesign")
	if outcome.Framework != "typescript" || outcome.ApprovalRule != "approve every external write" {
		t.Errorf("unexpected framework %q and approval rule %q", outcome.Framework, outcome.ApprovalRule)
	}
}

// T5: ProposeVariants checks the framework at the start of design; the pick checks it again at the end.
func TestProposeVariantsChecksTheFrameworkAtTheStartOfDesign(t *testing.T) {
	harness := newDesignTestHarness(t)
	changeService := &testutil.FakeFrameworkChangeService{}
	harness.frameworkChangeService = changeService

	_, err := harness.newService().ProposeVariants(context.Background(), 1)

	requireNoError(t, err, "ProposeVariants")
	if want := []string{"design start"}; !reflect.DeepEqual(changeService.GuardCalls, want) {
		t.Errorf("guard calls = %v, want %v", changeService.GuardCalls, want)
	}
}
