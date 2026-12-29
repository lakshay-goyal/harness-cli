package agent_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// 013 AL-4, MS-5: the next request holds what the person saw of a stopped answer and why it stopped, and no reasoning.
func TestAStoppedAnswerStaysInTheConversation(t *testing.T) {
	brokenStream := &openrouteradapters.ChatStreamError{Message: "the connection broke", EndedEarly: true}
	refused := &openrouteradapters.ChatStatusError{StatusCode: 401, Body: "no key"}
	testCases := []struct {
		name        string
		deltas      []types.ChatDelta
		failure     error
		pressesEsc  bool
		wantMessage string // "" when nothing is added
	}{
		{name: "Esc after some text", deltas: []types.ChatDelta{{ReasoningText: "secret thought"}, {ContentText: "I will use "}, {ContentText: "Slack because\n"}},
			failure: context.Canceled, pressesEsc: true, wantMessage: "I will use Slack because\n\n" + agent.InterruptedTurnNote},
		{name: "Esc before any text", deltas: []types.ChatDelta{{ReasoningText: "secret thought"}},
			failure: context.Canceled, pressesEsc: true, wantMessage: agent.InterruptedTurnNote},
		{name: "a broken stream after some text", deltas: []types.ChatDelta{{ContentText: "I will use"}},
			failure: brokenStream, wantMessage: "I will use\n\n" + agent.FailedAnswerNote},
		{name: "a refused call", failure: refused},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx, pressEsc := context.WithCancel(context.Background())
			defer pressEsc()
			chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Deltas: testCase.deltas, Err: testCase.failure}, {Response: testutil.AssistantText("done")}}}
			if testCase.pressesEsc {
				chatClient.BeforeAnswer = func(int) { pressEsc() }
			}
			service := newTestAgent(chatClient, t.TempDir())
			session := service.NewSession("m")

			firstError := service.RunTurn(ctx, session, "plan it", &testutil.FakeQuestionPrompter{}, &recordingObserver{})
			chatClient.BeforeAnswer = nil
			secondError := service.RunTurn(context.Background(), session, "but use email", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			if firstError == nil || secondError != nil {
				t.Fatalf("errors = %v and %v, want only the first turn to fail", firstError, secondError)
			}
			sent := chatClient.Requests[1].Messages[2 : len(chatClient.Requests[1].Messages)-1]
			if testCase.wantMessage == "" {
				if len(sent) != 0 {
					t.Errorf("messages between the prompts = %+v, want none", sent)
				}
				return
			}
			if len(sent) != 1 || sent[0].Role != openrouteradapters.ChatRoleAssistant || sent[0].Content != testCase.wantMessage ||
				sent[0].ReasoningDetails != nil || sent[0].ToolCalls != nil {
				t.Errorf("messages between the prompts = %+v, want one assistant message %q", sent, testCase.wantMessage)
			}
		})
	}
}

// 013 AL-4: an answer the provider ended because of a failure keeps the text the person saw. A filtered one does not.
func TestAnAnswerTheProviderEndedKeepsItsTextUnlessItWasFiltered(t *testing.T) {
	wantTextKept := map[string]bool{"error": true, "network_error": true, "content_filter": false}
	for reason, wantKept := range wantTextKept {
		t.Run(reason, func(t *testing.T) {
			answer := endedBecause(reason, testutil.AssistantText("I will use Slack"))
			answer.Deltas = []types.ChatDelta{{ContentText: "I will use Slack"}}
			service, _ := newAgentWithRecordedWaits(&testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{answer}}, nil)
			session := service.NewSession("m")

			err := service.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			var stopped *agenterrors.ErrAgentAnswerStopped
			lastMessage := session.Messages[len(session.Messages)-1]
			isKept := lastMessage.Role == openrouteradapters.ChatRoleAssistant && lastMessage.Content == "I will use Slack\n\n"+agent.FailedAnswerNote
			if !errors.As(err, &stopped) || isKept != wantKept || len(session.Messages) > 3 {
				t.Errorf("error = %v, last message = %+v; want ErrAgentAnswerStopped and the text kept: %v", err, lastMessage, wantKept)
			}
		})
	}
}

// 013 AL-4: Esc at the "Continue?" question is an interruption, not the step limit.
func TestEscAtTheContinueQuestionInterruptsTheTurn(t *testing.T) {
	ctx, pressEsc := context.WithCancel(context.Background())
	defer pressEsc()
	loop := toolCallAnswer("call", "read_project_file", `{"path":"x"}`)
	chatClient := &testutil.FakeChatClient{Fallback: &loop}
	service := newTestAgent(chatClient, t.TempDir())
	session := service.NewSession("m")

	err := service.RunTurn(ctx, session, "go", escPrompter{pressEsc}, &recordingObserver{})

	var cancelled *agenterrors.ErrAgentTurnCancelled
	if !errors.As(err, &cancelled) || len(chatClient.Requests) != agent.MaxAgentStepsPerTurn {
		t.Errorf("error = %v after %d calls, want ErrAgentTurnCancelled after %d", err, len(chatClient.Requests), agent.MaxAgentStepsPerTurn)
	}
	if last := session.Messages[len(session.Messages)-1]; last.Content != agent.InterruptedTurnNote {
		t.Errorf("last message = %+v, want the note about the stop", last)
	}
}

// escPrompter presses Esc while a question is open, as the screen's prompter reports it.
type escPrompter struct{ pressEsc context.CancelFunc }

func (prompter escPrompter) AsksPerson() bool { return true }

func (prompter escPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.pressEsc()
	return sharedmodels.Answer{}, sharederrors.NewErrPromptInputClosed(question.ID)
}

// 013 AL-4: the error of a tool that Esc ended is not what happened, and can name a flag forge does not have.
func TestEscWhileAToolRunsIsNotAToolFailure(t *testing.T) {
	ctx, pressEsc := context.WithCancel(context.Background())
	defer pressEsc()
	twoCalls := testutil.AssistantToolCall("call_1", "ask_user", `{"question":"Which inbox?","options":["work","home"]}`)
	twoCalls.Message.ToolCalls = append(twoCalls.Message.ToolCalls, testutil.AssistantToolCall("call_2", "project_status", `{}`).Message.ToolCalls...)
	service := newTestAgent(&testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: twoCalls}}}, t.TempDir())
	session := service.NewSession("m")

	err := service.RunTurn(ctx, session, "go", escPrompter{pressEsc}, &recordingObserver{})

	var cancelled *agenterrors.ErrAgentTurnCancelled
	if !errors.As(err, &cancelled) {
		t.Fatalf("error = %v, want ErrAgentTurnCancelled", err)
	}
	results := toolResultTexts(session)
	if len(results) != 2 || results[0] != agent.StoppedToolResult || results[1] != agent.InterruptedToolResult {
		t.Errorf("tool results = %q, want the stopped one and the one that never ran", results)
	}
	for _, message := range session.Messages[1:] {
		if strings.Contains(message.Content, "--answers") {
			t.Errorf("message = %q, want no flag that forge does not have", message.Content)
		}
	}
	if last := session.Messages[len(session.Messages)-1]; last.Role != openrouteradapters.ChatRoleAssistant || last.Content != agent.InterruptedTurnNote {
		t.Errorf("last message = %+v, want the note about the stop", last)
	}
}

// A tool that finished although the person pressed Esc keeps its result.
func TestEscKeepsTheResultOfAToolThatFinished(t *testing.T) {
	ctx, pressEsc := context.WithCancel(context.Background())
	defer pressEsc()
	tools := &escToolRunner{pressEsc: pressEsc}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{toolCallAnswer("call_1", "run_build", `{}`)}}
	service := agent.NewAgentService(types.AgentDependencies{ChatClient: chatClient, Tools: tools, Logger: testutil.DiscardLogger()})
	session := service.NewSession("m")

	err := service.RunTurn(ctx, session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if results := toolResultTexts(session); err == nil || len(results) != 1 || results[0] != "4 nodes" {
		t.Errorf("error = %v, tool results = %q; want the result kept", err, results)
	}
}

// escToolRunner is a toolbox whose tool finishes just when the person presses Esc.
type escToolRunner struct {
	recordingToolRunner
	pressEsc context.CancelFunc
}

func (tools *escToolRunner) Run(context.Context, types.ToolCall, types.Prompter) types.ToolResult {
	tools.pressEsc()
	return types.ToolResult{Text: "4 nodes"}
}

// 013 MS-4: every call that got an answer counts, also when it failed. A refused call does not. The screen hears about it.
func TestFailedModelCallsCountInTheSessionUsage(t *testing.T) {
	brokenStream := &openrouteradapters.ChatStreamError{Message: "the connection broke", EndedEarly: true}
	answerWithUsage := func(usage types.ChatUsage) types.ChatResponse { return types.ChatResponse{Usage: usage} }
	knownUsage := types.ChatUsage{PromptTokens: 10, CompletionTokens: 2, CostUSD: 0.02}
	goodAnswer := testutil.AssistantText("done")
	goodAnswer.Usage = types.ChatUsage{PromptTokens: 100, CompletionTokens: 5, CostUSD: 0.5}
	testCases := []struct {
		name   string
		script []testutil.ScriptedChatCall
		want   types.SessionUsage
	}{
		{name: "two broken tries, then an answer", script: []testutil.ScriptedChatCall{
			{Response: answerWithUsage(knownUsage), Err: brokenStream},
			{Response: answerWithUsage(types.ChatUsage{CostIsUnknown: true}), Err: brokenStream},
			{Response: goodAnswer}},
			want: types.SessionUsage{PromptTokens: 110, CompletionTokens: 7, CostUSD: 0.52, HasUnknownCost: true}},
		{name: "text, then a broken stream", script: []testutil.ScriptedChatCall{
			{Deltas: []types.ChatDelta{{ContentText: "Half"}}, Response: answerWithUsage(types.ChatUsage{CostIsUnknown: true}), Err: brokenStream}},
			want: types.SessionUsage{HasUnknownCost: true}},
		{name: "a refused call", script: []testutil.ScriptedChatCall{{Err: &openrouteradapters.ChatStatusError{StatusCode: 402, Body: "no credits"}}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service, _ := newAgentWithRecordedWaits(&testutil.FakeChatClient{Script: testCase.script}, nil)
			session := service.NewSession("m")
			observer := &recordingObserver{}

			_ = service.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, observer)

			if !reflect.DeepEqual(session.Usage, testCase.want) {
				t.Errorf("usage = %+v, want %+v", session.Usage, testCase.want)
			}
			if len(observer.events) == 0 || observer.events[len(observer.events)-1] != "model-call-finished" {
				t.Errorf("events = %v, want the screen to hear about the usage", observer.events)
			}
		})
	}
}

// 013 MS-4: a summary that failed after its answer began counts too.
func TestAFailedSummaryCountsInTheSessionUsage(t *testing.T) {
	failedSummary := testutil.ScriptedChatCall{Response: types.ChatResponse{Usage: types.ChatUsage{CostIsUnknown: true}}, Err: errors.New("broken answer")}
	service, _ := newAgentWithRecordedWaits(&testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{failedSummary}}, nil)
	session := sessionWithTwoRequests()

	_, err := service.CompactSession(context.Background(), session, requests.CompactConversationRequest{})

	if err == nil || !session.Usage.HasUnknownCost {
		t.Errorf("error = %v, usage = %+v; want an unknown cost", err, session.Usage)
	}
}
