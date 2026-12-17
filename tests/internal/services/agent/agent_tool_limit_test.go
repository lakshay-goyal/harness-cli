package agent_test

import (
	"context"
	"errors"
	"testing"

	agent "harness_cli/internal/services/agent"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// personContinuePrompter is a person at the terminal: it says Continue? answers are given in order.
type personContinuePrompter struct {
	answers   []string
	questions []sharedmodels.Question
}

func (prompter *personContinuePrompter) AsksPerson() bool { return true }

func (prompter *personContinuePrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	answer := sharedmodels.ConfirmAnswerNo
	if len(prompter.answers) > 0 {
		answer = prompter.answers[0]
		prompter.answers = prompter.answers[1:]
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{answer}}, nil
}

// T9: chat asks "Continue?" at step 25; yes gives 25 more steps, no ends the turn with what was done.
func TestChatAsksContinueAtStep25AndYesGives25More(t *testing.T) {
	if agent.MaxAgentStepsPerTurn != 25 {
		t.Fatalf("expected the chat step limit 25, got %d", agent.MaxAgentStepsPerTurn)
	}
	loop := testutil.ScriptedChatCall{Response: testutil.AssistantToolCall("call", "read_project_file", `{"path":"x"}`)}
	chatClient := &testutil.FakeChatClient{Fallback: &loop}
	service := newTestAgent(chatClient, t.TempDir())
	prompter := &personContinuePrompter{answers: []string{sharedmodels.ConfirmAnswerYes, sharedmodels.ConfirmAnswerNo}}

	err := service.RunTurn(context.Background(), service.NewSession("m"), "loop", prompter, &recordingObserver{})

	if err != nil {
		t.Fatalf("expected a turn that ended at the person's no, got %v", err)
	}
	if len(prompter.questions) != 2 {
		t.Fatalf("expected two Continue? questions (at step 25 and 50), got %d", len(prompter.questions))
	}
	if prompter.questions[0].Text != "Continue?" {
		t.Errorf("expected the exact question Continue?, got %q", prompter.questions[0].Text)
	}
	if len(chatClient.Requests) != 50 {
		t.Errorf("expected yes to give 25 more steps (50 calls), got %d", len(chatClient.Requests))
	}
}

// T9: no ends the turn at step 25 with what was done.
func TestChatNoAtContinueEndsTheTurnAtStep25(t *testing.T) {
	loop := testutil.ScriptedChatCall{Response: testutil.AssistantToolCall("call", "read_project_file", `{"path":"x"}`)}
	chatClient := &testutil.FakeChatClient{Fallback: &loop}
	service := newTestAgent(chatClient, t.TempDir())
	prompter := &personContinuePrompter{answers: []string{sharedmodels.ConfirmAnswerNo}}

	err := service.RunTurn(context.Background(), service.NewSession("m"), "loop", prompter, &recordingObserver{})

	if err != nil {
		t.Fatalf("expected no error when the person says no, got %v", err)
	}
	if len(chatClient.Requests) != 25 || len(prompter.questions) != 1 {
		t.Errorf("expected 25 calls and one question, got %d calls and %d questions", len(chatClient.Requests), len(prompter.questions))
	}
}

// T9: without a terminal it ends as today, with exit code 7.
func TestChatWithoutTerminalEndsWithExitCode7AtStep25(t *testing.T) {
	loop := testutil.ScriptedChatCall{Response: testutil.AssistantToolCall("call", "read_project_file", `{"path":"x"}`)}
	chatClient := &testutil.FakeChatClient{Fallback: &loop}
	service := newTestAgent(chatClient, t.TempDir())
	prompter := &testutil.FakeQuestionPrompter{}

	err := service.RunTurn(context.Background(), service.NewSession("m"), "loop", prompter, &recordingObserver{})

	var tooManySteps *agenterrors.ErrTooManyAgentSteps
	if !errors.As(err, &tooManySteps) || sharederrors.ExitCodeFor(err) != 7 {
		t.Fatalf("expected ErrTooManyAgentSteps with exit code 7, got %v", err)
	}
	if len(chatClient.Requests) != 25 || len(prompter.Questions) != 0 {
		t.Errorf("expected 25 calls and no question without a terminal, got %d calls and %d questions", len(chatClient.Requests), len(prompter.Questions))
	}
}
