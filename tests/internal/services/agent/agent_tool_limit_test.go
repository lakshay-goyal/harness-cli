package agent_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"

	agent "harness_cli/internal/services/agent"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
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

// 013 TD-4: after the same error twice, a call with corrected arguments runs for every tool whose arguments can fix
// the error. The cap of four errors in a row still holds.
func TestACorrectedCallRunsAfterTheSameErrorTwice(t *testing.T) {
	testCases := []struct {
		toolName  string
		wrong     string
		corrected string
	}{
		{"run_simulation", `{"window":2}`, `{"window":"14d"}`},
		{"ask_user", `{"question":1}`, `{"question":"Which inbox?","options":["work","home"]}`},
		{"remember", `{"name":1}`, `{"scope":"project","kind":"fact","name":"a","description":"b"}`},
		{"forget_memory", `{"name":1}`, `{"scope":"project","kind":"fact","name":"a"}`},
		{"collect_acceptance", `{"run_id":1,"channel":1}`, `{}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.toolName, func(t *testing.T) {
			tools := &recordingToolRunner{failingArguments: testCase.wrong}
			chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
				toolCallAnswer("call_1", testCase.toolName, testCase.wrong),
				toolCallAnswer("call_2", testCase.toolName, testCase.wrong),
				toolCallAnswer("call_3", testCase.toolName, testCase.wrong),
				toolCallAnswer("call_4", testCase.toolName, testCase.corrected),
				{Response: testutil.AssistantText("done")},
			}}
			service := agent.NewAgentService(types.AgentDependencies{ChatClient: chatClient, Tools: tools, Logger: testutil.DiscardLogger()})

			err := service.RunTurn(context.Background(), service.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			want := []string{testCase.wrong, testCase.wrong, testCase.corrected}
			if err != nil || !slices.Equal(tools.arguments, want) {
				t.Errorf("error = %v, calls that ran = %q; want the repeated call refused and the corrected one run", err, tools.arguments)
			}
		})
	}
}

func TestFourErrorsInARowStillStopAToolWhoseArgumentsChange(t *testing.T) {
	tools := &recordingToolRunner{failsAlways: true}
	script := []testutil.ScriptedChatCall{}
	for _, window := range []string{"1w", "2w", "3w", "4w", "5w"} {
		script = append(script, toolCallAnswer("call_"+window, "run_simulation", `{"window":"`+window+`"}`))
	}
	script = append(script, testutil.ScriptedChatCall{Response: testutil.AssistantText("done")})
	service := agent.NewAgentService(types.AgentDependencies{ChatClient: &testutil.FakeChatClient{Script: script}, Tools: tools, Logger: testutil.DiscardLogger()})

	err := service.RunTurn(context.Background(), service.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err != nil || len(tools.arguments) != 4 {
		t.Errorf("error = %v, calls that ran = %q; want the fifth refused", err, tools.arguments)
	}
}

// 013 TO-1: the details of a failed step hold run ids, costs and paths that change every time. Only the text before them
// says whether it is the same error.
func TestTheSameErrorWithOtherDetailsIsTheSameError(t *testing.T) {
	tools := &detailedFailureRunner{}
	script := []testutil.ScriptedChatCall{}
	for _, callID := range []string{"call_1", "call_2", "call_3"} {
		script = append(script, toolCallAnswer(callID, "run_verify", `{}`))
	}
	script = append(script, testutil.ScriptedChatCall{Response: testutil.AssistantText("done")})
	service := agent.NewAgentService(types.AgentDependencies{ChatClient: &testutil.FakeChatClient{Script: script}, Tools: tools, Logger: testutil.DiscardLogger()})

	err := service.RunTurn(context.Background(), service.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err != nil || len(tools.arguments) != 2 {
		t.Errorf("error = %v, calls that ran = %d; want the third call refused", err, len(tools.arguments))
	}
}

// detailedFailureRunner is a toolbox whose stage fails with the same error and a new report path every time.
type detailedFailureRunner struct{ recordingToolRunner }

func (tools *detailedFailureRunner) Run(_ context.Context, call types.ToolCall, _ types.Prompter) types.ToolResult {
	tools.arguments = append(tools.arguments, call.Arguments)
	report := strconv.Itoa(len(tools.arguments))
	return types.ToolResult{IsError: true, Text: "error: 2 checks failed\n" + agent.ToolFailureDetailsStart + "\n{\"report_path\":\".forge/verify/" + report + "\"}"}
}

// recordingToolRunner is a toolbox whose tools fail for one text of arguments, or always.
type recordingToolRunner struct {
	failingArguments string
	failsAlways      bool
	arguments        []string // of every call that ran
}

func (tools *recordingToolRunner) Names() []string { return []string{} }
func (tools *recordingToolRunner) Definitions() []types.ToolDefinition {
	return []types.ToolDefinition{}
}

func (tools *recordingToolRunner) Run(_ context.Context, call types.ToolCall, _ types.Prompter) types.ToolResult {
	tools.arguments = append(tools.arguments, call.Arguments)
	if tools.failsAlways || call.Arguments == tools.failingArguments {
		return types.ToolResult{Text: "error: the arguments are wrong", IsError: true}
	}
	return types.ToolResult{Text: "ok"}
}
