package agent_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// endedBecause is a model answer with the reason why the model stopped.
func endedBecause(finishReason string, response types.ChatResponse) testutil.ScriptedChatCall {
	response.FinishReason = finishReason
	return testutil.ScriptedChatCall{Response: response}
}

// lastRequestMessage is the last message of one model call.
func lastRequestMessage(request types.ChatRequest) types.ChatMessage {
	return request.Messages[len(request.Messages)-1]
}

// countEmptyAssistantMessages counts the assistant messages that hold neither text nor a tool call.
func countEmptyAssistantMessages(session *types.Session) int {
	count := 0
	for _, message := range session.Messages {
		if message.Role == openrouteradapters.ChatRoleAssistant && message.Content == "" && len(message.ToolCalls) == 0 {
			count++
		}
	}
	return count
}

// 013 AL-1, MS-1, TD-7: the arguments of a cut answer may be cut too, so no tool of it runs. The model is told to send
// each call again, and the broken arguments are not sent back to the provider.
func TestRunTurnDoesNotRunToolCallsOfACutAnswer(t *testing.T) {
	cutAnswer := testutil.AssistantToolCall("call_1", "ask_user", `{"question":"Which inbox?","options":["work","home"]}`)
	cutAnswer.Message.ToolCalls = append(cutAnswer.Message.ToolCalls,
		testutil.AssistantToolCall("call_2", "read_project_file", `{"path":"no`).Message.ToolCalls...)
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		endedBecause("length", cutAnswer), {Response: testutil.AssistantText("done")}}}
	service := newTestAgent(chatClient, t.TempDir())
	session := service.NewSession("m")
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"work"}}
	observer := &recordingObserver{}

	err := service.RunTurn(context.Background(), session, "go", prompter, observer)

	if err != nil || len(chatClient.Requests) != 2 {
		t.Fatalf("error = %v, model calls = %d; want the cut answer and a second call", err, len(chatClient.Requests))
	}
	if len(prompter.Questions) != 0 {
		t.Errorf("questions = %d, want no tool of the cut answer to run", len(prompter.Questions))
	}
	results := toolResultTexts(session)
	if len(results) != 2 || results[0] != agent.CutAnswerToolResult || results[1] != agent.CutAnswerToolResult {
		t.Errorf("tool results = %q, want one refusal per call", results)
	}
	sentBack := chatClient.Requests[1].Messages[2].ToolCalls
	if sentBack[0].Function.Arguments != `{"question":"Which inbox?","options":["work","home"]}` || sentBack[1].Function.Arguments != "{}" {
		t.Errorf("tool calls in the history = %+v, want valid arguments kept and broken ones replaced by {}", sentBack)
	}
	wantEvents := "model-call-finished|tool-started:ask_user|tool-finished:ask_user:error|" +
		"tool-started:read_project_file|tool-finished:read_project_file:error|model-call-finished"
	if strings.Join(observer.events, "|") != wantEvents {
		t.Errorf("events = %v, want both refusals shown", observer.events)
	}
}

// A provider may refuse to read back broken JSON, and then every later call of the conversation would fail. So the tool
// reports the broken arguments, and the conversation keeps {} in their place.
func TestRunTurnNeverSendsBrokenArgumentsBack(t *testing.T) {
	twoCalls := testutil.AssistantToolCall("call_1", "read_project_file", `{"path":"a`)
	twoCalls.Message.ToolCalls = append(twoCalls.Message.ToolCalls,
		testutil.AssistantToolCall("call_2", "read_project_file", `{"path":"missing.md"}`).Message.ToolCalls...)
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		endedBecause("tool_calls", twoCalls), {Response: testutil.AssistantText("done")}}}
	service := newTestAgent(chatClient, t.TempDir())
	session := service.NewSession("m")

	err := service.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err != nil || len(chatClient.Requests) != 2 {
		t.Fatalf("error = %v, model calls = %d; want 2", err, len(chatClient.Requests))
	}
	sentBack := chatClient.Requests[1].Messages[2].ToolCalls
	if sentBack[0].Function.Arguments != "{}" || sentBack[1].Function.Arguments != `{"path":"missing.md"}` {
		t.Errorf("tool calls in the history = %+v, want {} for the broken arguments and the others unchanged", sentBack)
	}
	if results := toolResultTexts(session); len(results) != 2 || !strings.Contains(results[0], "the arguments of read_project_file are not valid") {
		t.Errorf("tool results = %q, want the first one to report the broken JSON", results)
	}
}

// Answers whose tool calls are cut every time count as steps, so the turn ends at the step limit.
func TestRunTurnWithToolCallsCutEveryTimeStopsAtTheStepLimit(t *testing.T) {
	cutAnswer := endedBecause("length", testutil.AssistantToolCall("call_1", "read_project_file", `{"pa`))
	chatClient := &testutil.FakeChatClient{Fallback: &cutAnswer}
	service := newTestAgent(chatClient, t.TempDir())

	err := service.RunTurn(context.Background(), service.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var tooManySteps *agenterrors.ErrTooManyAgentSteps
	if !errors.As(err, &tooManySteps) || len(chatClient.Requests) != agent.MaxAgentStepsPerTurn {
		t.Fatalf("error = %v after %d calls, want ErrTooManyAgentSteps after %d", err, len(chatClient.Requests), agent.MaxAgentStepsPerTurn)
	}
}

// 013 AL-1, MS-1: a cut or an empty answer is not the end of the turn. The model is asked once to go on.
func TestRunTurnAsksTheModelToGoOnAfterAnIncompleteAnswer(t *testing.T) {
	testCases := []struct {
		name              string
		answer            testutil.ScriptedChatCall
		wantRoles         string
		wantInstruction   string
		wantKeptFirstHalf bool
	}{
		{name: "cut in the middle of a sentence", answer: endedBecause("length", testutil.AssistantText("Half a")),
			wantRoles: "system user assistant user assistant", wantInstruction: agent.CutAnswerInstruction, wantKeptFirstHalf: true},
		{name: "cut before the first word", answer: endedBecause("length", testutil.AssistantText("")),
			wantRoles: "system user user assistant", wantInstruction: agent.EmptyAnswerInstruction},
		{name: "empty although the model says it is done", answer: endedBecause("stop", testutil.AssistantText(" \n")),
			wantRoles: "system user user assistant", wantInstruction: agent.EmptyAnswerInstruction},
		{name: "empty without a reason", answer: endedBecause("", testutil.AssistantText("")),
			wantRoles: "system user user assistant", wantInstruction: agent.EmptyAnswerInstruction},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
				testCase.answer, endedBecause("stop", testutil.AssistantText("The answer."))}}
			service := newTestAgent(chatClient, t.TempDir())
			session := service.NewSession("m")

			err := service.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			if err != nil || len(chatClient.Requests) != 2 {
				t.Fatalf("error = %v, model calls = %d; want one more call and no error", err, len(chatClient.Requests))
			}
			instruction := lastRequestMessage(chatClient.Requests[1])
			if instruction.Role != openrouteradapters.ChatRoleUser || instruction.Content != testCase.wantInstruction {
				t.Errorf("last message = %+v, want %q", instruction, testCase.wantInstruction)
			}
			roles := []string{}
			for _, message := range session.Messages {
				roles = append(roles, message.Role)
			}
			if strings.Join(roles, " ") != testCase.wantRoles {
				t.Errorf("roles = %v, want %s", roles, testCase.wantRoles)
			}
			if testCase.wantKeptFirstHalf && session.Messages[2].Content != "Half a" {
				t.Errorf("first half = %q, want it kept", session.Messages[2].Content)
			}
			if session.TurnCount != 1 {
				t.Errorf("turn count = %d, want 1: Forge's own instruction is not a turn of the person", session.TurnCount)
			}
		})
	}
}

// 013 AL-1, MS-1: the second incomplete answer of a turn is an error, so forge -p does not exit 0.
func TestRunTurnReportsASecondIncompleteAnswer(t *testing.T) {
	testCases := []struct {
		name         string
		second       testutil.ScriptedChatCall
		wantCut      bool
		wantLastText string
	}{
		{name: "empty twice", second: endedBecause("stop", testutil.AssistantText(""))},
		{name: "empty, then cut", second: endedBecause("length", testutil.AssistantText("Half a")), wantCut: true, wantLastText: "Half a"},
		{name: "empty, then all output spent on thinking", second: endedBecause("length", testutil.AssistantText("")), wantCut: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// A tool call in between does not give the model another chance.
			chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
				endedBecause("stop", testutil.AssistantText("")),
				toolCallAnswer("call_1", "read_project_file", `{"path":"x"}`),
				testCase.second,
			}}
			service := newTestAgent(chatClient, t.TempDir())
			session := service.NewSession("m")

			err := service.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			var incomplete *agenterrors.ErrAgentAnswerIncomplete
			if !errors.As(err, &incomplete) || incomplete.WasCut != testCase.wantCut || len(chatClient.Requests) != 3 {
				t.Fatalf("error = %v after %d calls, want ErrAgentAnswerIncomplete with cut = %v after 3", err, len(chatClient.Requests), testCase.wantCut)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable || !strings.Contains(err.Error(), "twice") {
				t.Errorf("error = %v with exit code %d, want exit code 9", err, sharederrors.ExitCodeFor(err))
			}
			if countEmptyAssistantMessages(session) != 0 {
				t.Errorf("messages = %+v, want no empty assistant message", session.Messages)
			}
			if agent.LastAssistantText(session) != testCase.wantLastText {
				t.Errorf("last text = %q, want %q", agent.LastAssistantText(session), testCase.wantLastText)
			}
		})
	}
}

// The next prompt of the person gives the model a new chance.
func TestRunTurnAsksToGoOnAgainInTheNextTurn(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Response: testutil.AssistantText("")}, {Response: testutil.AssistantText("one")},
		{Response: testutil.AssistantText("")}, {Response: testutil.AssistantText("two")},
	}}
	service := newTestAgent(chatClient, t.TempDir())
	session := service.NewSession("m")
	for _, prompt := range []string{"first", "second"} {
		if err := service.RunTurn(context.Background(), session, prompt, &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
			t.Fatalf("RunTurn(%q) error = %v", prompt, err)
		}
	}
}

// 013 MS-1: an answer the provider stopped is an error that names the reason, whatever the answer already held. Its
// tokens were paid for, so they still count.
func TestRunTurnReportsAnAnswerTheProviderStopped(t *testing.T) {
	for _, reason := range []string{"content_filter", "error", "network_error"} {
		for name, answer := range map[string]types.ChatResponse{
			"empty": testutil.AssistantText(""), "text": testutil.AssistantText("I can"),
			"tool call": testutil.AssistantToolCall("call_1", "ask_user", `{"question":"Which inbox?","options":["work","home"]}`),
		} {
			t.Run(reason+" "+name, func(t *testing.T) {
				answer.Usage.PromptTokens = 10
				chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{endedBecause(reason, answer)}}
				service := newTestAgent(chatClient, t.TempDir())
				session := service.NewSession("m")
				prompter := &testutil.FakeQuestionPrompter{}

				err := service.RunTurn(context.Background(), session, "go", prompter, &recordingObserver{})

				var stopped *agenterrors.ErrAgentAnswerStopped
				if !errors.As(err, &stopped) || !strings.Contains(err.Error(), reason) || sharederrors.ExitCodeFor(err) != 9 {
					t.Fatalf("error = %v, want ErrAgentAnswerStopped that names %s with exit code 9", err, reason)
				}
				if len(chatClient.Requests) != 1 || len(prompter.Questions) != 0 || len(session.Messages) != 2 {
					t.Errorf("model calls = %d, questions = %d, messages = %d; want the answer left out", len(chatClient.Requests), len(prompter.Questions), len(session.Messages))
				}
				if session.Usage.PromptTokens != 10 {
					t.Errorf("prompt tokens = %d, want the 10 of the stopped answer", session.Usage.PromptTokens)
				}
			})
		}
	}
}

// 013 RE-5: the person reads the reason and what to do next, not the raw JSON.
func TestRunTurnSaysWhatToDoAfterAModelError(t *testing.T) {
	testCases := []struct {
		name       string
		failure    error
		wantReason string
		wantAdvice string
	}{
		{"401", &openrouteradapters.ChatStatusError{StatusCode: 401, Body: `{"error":{"code":401,"message":"User not found."}}`}, "User not found. Save", "forge login"},
		{"402", &openrouteradapters.ChatStatusError{StatusCode: 402, Body: `{"error":{"code":402,"message":"Insufficient credits"}}`}, "Insufficient credits", "openrouter.ai/credits"},
		{"404", &openrouteradapters.ChatStatusError{StatusCode: 404, Body: `{"error":{"code":404,"message":"No endpoints found for m."}}`}, "No endpoints found", "(/model in the chat, --model with forge -p)"},
		{"429", &openrouteradapters.ChatStatusError{StatusCode: 429, Body: `{"error":{"code":429,"message":"Rate limit exceeded"}}`}, "Rate limit exceeded", `Wait a moment, then type "continue" in the chat, or run forge -p again`},
		{"429 inside the stream", &openrouteradapters.ChatStreamError{Code: 429, Message: "Provider returned error", ProviderReason: "too many requests"}, "too many requests", `Wait a moment, then type "continue" in the chat, or run forge -p again`},
		{"an HTML page", &openrouteradapters.ChatStatusError{StatusCode: 400, Body: "<html>\n<title>Bad gateway</title>" + strings.Repeat(" word", 5000)}, "HTTP 400: <html> <title>Bad gateway</title>", ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Fallback: &testutil.ScriptedChatCall{Err: testCase.failure}}
			service, _ := newAgentWithRecordedWaits(chatClient, nil)

			err := service.RunTurn(context.Background(), service.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			if err == nil || !strings.Contains(err.Error(), testCase.wantReason) || !strings.Contains(err.Error(), testCase.wantAdvice) {
				t.Fatalf("error = %v, want the reason %q and the advice %q", err, testCase.wantReason, testCase.wantAdvice)
			}
			if strings.Contains(err.Error(), "{") || len(err.Error()) > 500 {
				t.Errorf("error = %q (%d bytes), want a short text without JSON", err, len(err.Error()))
			}
		})
	}
}
