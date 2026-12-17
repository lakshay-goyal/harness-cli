package verify_test

import (
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"
)

// fixRaisePrompter is a person answering the raise-thinking question.
type fixRaisePrompter struct {
	answers   []sharedmodels.Answer
	err       error
	questions []sharedmodels.Question
}

// AsksPerson says a person answers this prompter.
func (prompter *fixRaisePrompter) AsksPerson() bool { return true }

// Ask records the question and answers with the scripted answer or error.
func (prompter *fixRaisePrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	if prompter.err != nil {
		return sharedmodels.Answer{}, prompter.err
	}
	if len(prompter.answers) == 0 {
		return sharedmodels.Answer{QuestionID: question.ID, Values: []string{sharedmodels.ConfirmAnswerNo}}, nil
	}
	answer := prompter.answers[0]
	prompter.answers = prompter.answers[1:]
	answer.QuestionID = question.ID
	return answer, nil
}

// fixLoopRaiseFixture scripts two failed repairs and then a passing third try.
func fixLoopRaiseFixture(t *testing.T) *fixLoopFixture {
	t.Helper()
	fixture := newFixLoopFixture(t)
	fixture.phaseService.difficulty = 3
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-3.json", fixLoopDraftMessage),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-4.json", false),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-5.json", true),
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"), fixLoopDraftAnswer(t, "2"), fixLoopDraftAnswer(t, "3"))
	return fixture
}

// runWithPrompter runs the scripted loop with the given prompter.
func fixLoopRunWithPrompter(fixture *fixLoopFixture, prompter types.Prompter) (types.FixLoopOutcome, error) {
	return fixture.newService().RunFixLoop(fixture.ctx, types.FixLoopRequest{
		Verify: requests.VerifyRequest{}, MaxTries: verify.UseConfiguredFixTries, Prompter: prompter,
	})
}

// S09-090: after two failed repairs a person's yes raises the saved number and the next repair thinks longer.
func TestRunFixLoopAsksToRaiseThinkingAfterTwoFailedRepairsAndRaisesOnYes(t *testing.T) {
	fixture := fixLoopRaiseFixture(t)
	prompter := &fixRaisePrompter{answers: []sharedmodels.Answer{{Values: []string{sharedmodels.ConfirmAnswerYes}}}}

	outcome, err := fixLoopRunWithPrompter(fixture, prompter)

	if err != nil || outcome.TriesUsed != 3 {
		t.Fatalf("expected three tries and no error, got %+v, %v", outcome, err)
	}
	if len(prompter.questions) != 1 {
		t.Fatalf("questions = %+v, want one raise question", prompter.questions)
	}
	question := prompter.questions[0]
	if question.Kind != sharedmodels.QuestionKindConfirm || !strings.Contains(question.Text, "3") || !strings.Contains(question.Text, "4") {
		t.Errorf("question = %+v, want a confirm question naming 3 and 4", question)
	}
	if fixture.phaseService.difficulty != 4 || len(fixture.phaseService.setDifficulty) != 1 ||
		fixture.phaseService.setDifficulty[0].Number != 4 || fixture.phaseService.setDifficulty[0].SetBy != sharedmodels.ComplexitySetByUser {
		t.Errorf("saved difficulty = %d, calls = %+v; want one user change to 4", fixture.phaseService.difficulty, fixture.phaseService.setDifficulty)
	}
	if len(fixture.coreAdapter.requests) != 3 {
		t.Fatalf("builder requests = %d, want 3", len(fixture.coreAdapter.requests))
	}
	if fixture.coreAdapter.requests[0].ThinkingLevel != "low" || fixture.coreAdapter.requests[1].ThinkingLevel != "low" {
		t.Errorf("first two thinking levels = %q, %q; want low", fixture.coreAdapter.requests[0].ThinkingLevel, fixture.coreAdapter.requests[1].ThinkingLevel)
	}
	if fixture.coreAdapter.requests[2].ThinkingLevel != "medium" {
		t.Errorf("third thinking level = %q, want medium after raising 3 to 4", fixture.coreAdapter.requests[2].ThinkingLevel)
	}
}

// S09-090: no answer, a no, or nobody there means the number is never raised.
func TestRunFixLoopRaisesThinkingOnlyOnAPersonsYes(t *testing.T) {
	testCases := []struct {
		name     string
		prompter types.Prompter
		wantAsk  bool
	}{
		{"explicit no", &fixRaisePrompter{answers: []sharedmodels.Answer{{Values: []string{sharedmodels.ConfirmAnswerNo}}}}, true},
		{"empty answer", &fixRaisePrompter{answers: []sharedmodels.Answer{{Values: []string{}}}}, true},
		{"input closed", &fixRaisePrompter{err: sharederrors.NewErrPromptInputClosed("verify.raise_thinking")}, true},
		{"no prompter", nil, false},
		{"nobody there", &testutilQuestionPrompter{values: []string{sharedmodels.ConfirmAnswerYes}}, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := fixLoopRaiseFixture(t)

			_, err := fixLoopRunWithPrompter(fixture, testCase.prompter)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if fixture.phaseService.difficulty != 3 || len(fixture.phaseService.setDifficulty) != 0 {
				t.Errorf("difficulty = %d, changes = %+v; want unchanged 3", fixture.phaseService.difficulty, fixture.phaseService.setDifficulty)
			}
			if testCase.prompter == nil {
				return
			}
			if person, ok := testCase.prompter.(*fixRaisePrompter); ok && (len(person.questions) == 1) != testCase.wantAsk {
				t.Errorf("asked = %d questions, want asked=%v", len(person.questions), testCase.wantAsk)
			}
			if fixture.coreAdapter.requests[2].ThinkingLevel != "low" {
				t.Errorf("third thinking level = %q, want low when not raised", fixture.coreAdapter.requests[2].ThinkingLevel)
			}
		})
	}
}

// testutilQuestionPrompter answers yes but does not say a person is there.
type testutilQuestionPrompter struct {
	types.Prompter
	values    []string
	questions []sharedmodels.Question
}

// Ask records the question and gives the scripted values.
func (prompter *testutilQuestionPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	return sharedmodels.Answer{QuestionID: question.ID, Values: prompter.values}, nil
}
