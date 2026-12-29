package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/requests"
	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// slowToolRunner is a toolbox whose tools take three seconds on the test's clock and return the given result.
type slowToolRunner struct {
	recordingToolRunner
	clock  *movableClock
	result types.ToolResult
}

func (tools *slowToolRunner) Run(context.Context, types.ToolCall, types.Prompter) types.ToolResult {
	tools.clock.now = tools.clock.now.Add(3 * time.Second)
	return tools.result
}

// movableClock is a clock the test moves.
type movableClock struct{ now time.Time }

func (clock *movableClock) read() time.Time { return clock.now }

// newAgentWithClock builds an agent on a movable clock that sends its events to the sink.
func newAgentWithClock(chatClient *testutil.FakeChatClient, tools types.AgentToolbox, sink types.EventSink, clock *movableClock) types.AgentService {
	return agent.NewAgentService(types.AgentDependencies{
		ChatClient: chatClient, Tools: tools, Logger: testutil.DiscardLogger(), CurrentTime: clock.read,
		SecretScanner: shared.NewSecretScanner(), EventSink: sink, EventRunID: func() string { return "run-chat" },
	})
}

// chatToolsOf returns the payload of every chat_tool event.
func chatToolsOf(t *testing.T, events []types.Event) []types.ChatToolData {
	t.Helper()
	chatTools := []types.ChatToolData{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeChatTool {
			continue
		}
		var chatTool types.ChatToolData
		if err := json.Unmarshal(event.Data, &chatTool); err != nil {
			t.Fatalf("event data is not ChatToolData: %s", event.Data)
		}
		chatTools = append(chatTools, chatTool)
	}
	return chatTools
}

// 013 OB-1: every tool call of the chat is in the event log: good, failed, refused and cut ones.
func TestEveryToolCallOfTheChatSendsOneEvent(t *testing.T) {
	clock := &movableClock{now: testutil.FixedClock()()}
	sink := &testutil.RecordingEventSink{}
	tools := &slowToolRunner{clock: clock, result: types.ToolResult{Text: "error: node 2 failed", IsError: true}}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		endedBecause("length", testutil.AssistantToolCall("call_0", "run_build", `{"no`)),
		toolCallAnswer("call_1", "run_build", `{"a": 1}`),
		toolCallAnswer("call_2", "run_build", `{"a": 1}`),
		toolCallAnswer("call_3", "run_build", `{"a": 1}`), // refused after the same error twice
		{Response: testutil.AssistantText("done")},
	}}
	service := newAgentWithClock(chatClient, tools, sink, clock)
	session := service.NewSession("m")

	if err := service.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}

	chatTools := chatToolsOf(t, sink.Events)
	if len(chatTools) != 4 {
		t.Fatalf("chat_tool events = %+v, want four", chatTools)
	}
	cut, failed, refused := chatTools[0], chatTools[1], chatTools[3]
	if cut.Error != agent.CutAnswerToolResult || !cut.IsError || cut.ToolUseID != "call_0" {
		t.Errorf("cut call = %+v, want its refusal", cut)
	}
	if failed.SessionID != session.ID || failed.Turn != 1 || failed.ToolUseID != "call_1" || failed.Tool != "run_build" ||
		string(failed.Arguments) != `{"a":1}` || !failed.IsError || failed.Error != "error: node 2 failed" ||
		failed.ResultLength != len("error: node 2 failed") || failed.DurationMS != 3000 {
		t.Errorf("failed call = %+v", failed)
	}
	if refused.ToolUseID != "call_3" || !refused.IsError || !strings.HasPrefix(refused.Error, "not run: run_build failed twice") || refused.DurationMS != 0 {
		t.Errorf("refused call = %+v, want the refusal", refused)
	}
}

// 013 OB-1: a good result is not stored, secrets go before the text is cut, and broken arguments are stored as text.
func TestAChatToolEventHoldsNoResultAndNoSecret(t *testing.T) {
	longErrorWithKey := "error: " + strings.Repeat("a b ", 495) + "token " + fakeOpenRouterKey + strings.Repeat(" c", 500)
	testCases := []struct {
		name          string
		arguments     string
		result        types.ToolResult
		wantArguments string
	}{
		{"a good result", `{"path":"x"}`, types.ToolResult{Text: "the file's text"}, `{"path":"x"}`},
		{"a key in the arguments", `{"token":"` + fakeOpenRouterKey + `"}`, types.ToolResult{Text: "ok"}, `{"token":"` + shared.RedactionMarker + `"}`},
		{"a key where a long error is cut", `{}`, types.ToolResult{Text: longErrorWithKey, IsError: true}, `{}`},
		{"arguments that are not JSON", `{"a`, types.ToolResult{Text: "ok"}, `"{\"a"`},
		{"no arguments", ``, types.ToolResult{Text: "ok"}, `""`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			clock := &movableClock{now: testutil.FixedClock()()}
			sink := &testutil.RecordingEventSink{}
			chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{toolCallAnswer("call_1", "read_project_file", testCase.arguments), {Response: testutil.AssistantText("done")}}}
			service := newAgentWithClock(chatClient, &slowToolRunner{clock: clock, result: testCase.result}, sink, clock)

			err := service.RunTurn(context.Background(), service.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			chatTools := chatToolsOf(t, sink.Events)
			if err != nil || len(chatTools) != 1 {
				t.Fatalf("error = %v, chat_tool events = %+v; want one", err, chatTools)
			}
			chatTool := chatTools[0]
			if string(chatTool.Arguments) != testCase.wantArguments || chatTool.ResultLength != len(testCase.result.Text) {
				t.Errorf("event = %+v, want the arguments %s", chatTool, testCase.wantArguments)
			}
			if (chatTool.Error != "") != testCase.result.IsError || len(chatTool.Error) > 2010 {
				t.Errorf("error text = %q (%d bytes), want it only for an error, and cut", chatTool.Error, len(chatTool.Error))
			}
			for _, event := range sink.Events {
				if strings.Contains(string(event.Data), fakeOpenRouterKey[:12]) || strings.Contains(string(event.Data), "the file's text") {
					t.Errorf("event = %s, want no key and no result", event.Data)
				}
			}
		})
	}
}

// 013 OB-2: the event of a model call has OpenRouter's id, also when the call failed.
func TestModelCallEventNamesTheGenerationID(t *testing.T) {
	sink := &testutil.RecordingEventSink{}
	goodAnswer := testutil.AssistantText("done")
	goodAnswer.GenerationID = "gen-2"
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Response: types.ChatResponse{GenerationID: "gen-1", Usage: types.ChatUsage{PromptTokens: 5, CostUSD: 0.25}}, Err: &openrouteradapters.ChatStreamError{EndedEarly: true}},
		{Response: goodAnswer},
	}}
	service, _ := newAgentWithRecordedWaits(chatClient, sink)

	err := service.RunTurn(context.Background(), service.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	modelCalls, _ := testutil.SplitModelCalls(t, sink.Events)
	if err != nil || len(modelCalls) != 2 || modelCalls[0].GenerationID != "gen-1" || modelCalls[1].GenerationID != "gen-2" {
		t.Fatalf("error = %v, model calls = %+v; want both ids", err, modelCalls)
	}
	if modelCalls[0].CostUSD == nil || *modelCalls[0].CostUSD != 0.25 || modelCalls[0].InputTokens != 5 {
		t.Errorf("failed call = %+v, want the cost that arrived before the error", modelCalls[0])
	}
}

// withRunTimes gives events the elapsed time the event log would give them.
func withRunTimes(events []types.Event, times []time.Time) []types.Event {
	for index := range events {
		events[index].ElapsedMS = times[index].Sub(times[0]).Milliseconds()
	}
	return events
}

// timedSink keeps the events and when they came.
type timedSink struct {
	testutil.RecordingEventSink
	clock *movableClock
	times []time.Time
}

func (sink *timedSink) Emit(event types.Event) error {
	sink.times = append(sink.times, sink.clock.now)
	return sink.RecordingEventSink.Emit(event)
}

// 013 OB-4: the hours at the empty prompt are the person's time, not Forge's work, whatever comes after them.
func TestTimeAtTheEmptyPromptIsNotWorkingTime(t *testing.T) {
	answerInOneMinute := testutil.AssistantText(`{"session_summary": "done", "memory_operations": []}`)
	afterTheWait := map[string]func(service types.AgentService, session *types.Session) error{
		"another prompt": func(service types.AgentService, session *types.Session) error {
			return service.RunTurn(context.Background(), session, "second", &testutil.FakeQuestionPrompter{}, &recordingObserver{})
		},
		"the reflection at exit": func(service types.AgentService, session *types.Session) error {
			_, err := service.ReflectOnSession(context.Background(), session, approveAll())
			return err
		},
		"/compact": func(service types.AgentService, session *types.Session) error {
			_, err := service.CompactSession(context.Background(), session, requests.CompactConversationRequest{})
			return err
		},
	}
	for name, goOn := range afterTheWait {
		t.Run(name, func(t *testing.T) {
			clock := &movableClock{now: testutil.FixedClock()()}
			sink := &timedSink{clock: clock}
			chatClient := &testutil.FakeChatClient{Fallback: &testutil.ScriptedChatCall{Response: answerInOneMinute},
				BeforeAnswer: func(int) { clock.now = clock.now.Add(time.Minute) }}
			service := newAgentWithClock(chatClient, &recordingToolRunner{}, sink, clock)
			session := sessionWithTwoRequests()
			if err := service.RunTurn(context.Background(), session, "first", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
				t.Fatalf("RunTurn() error = %v", err)
			}
			clock.now = clock.now.Add(8 * time.Hour)

			err := goOn(service, session)

			split := shared.SplitRunTime(withRunTimes(sink.Events, sink.times), "run-chat")
			if err != nil || split.WaitingMS != (8*time.Hour).Milliseconds() || split.WorkingMS != time.Minute.Milliseconds() {
				t.Errorf("error = %v, split = %+v; want eight hours of waiting and one minute of work", err, split)
			}
		})
	}
}

// The first prompt of a session has no wait before it, and a refused prompt does not end one.
func TestOnlyAPromptThatStartsWorkEndsTheWait(t *testing.T) {
	clock := &movableClock{now: testutil.FixedClock()()}
	sink := &testutil.RecordingEventSink{}
	service := newAgentWithClock(&testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText("done")}, {Response: testutil.AssistantText("done")}}}, &recordingToolRunner{}, sink, clock)
	session := service.NewSession("m")
	for _, prompt := range []string{"first", " ", "second"} {
		_ = service.RunTurn(context.Background(), session, prompt, &testutil.FakeQuestionPrompter{}, &recordingObserver{})
		clock.now = clock.now.Add(time.Hour)
	}

	_, waits := testutil.SplitModelCalls(t, sink.Events)
	if len(waits) != 1 {
		t.Fatalf("events beside the model calls = %+v, want one wait", waits)
	}
	var wait types.WaitingForUserData
	if err := json.Unmarshal(waits[0].Data, &wait); err != nil || waits[0].Type != eventadapters.EventTypeWaitingForUser {
		t.Fatalf("event = %+v (%v), want waiting_for_user", waits[0], err)
	}
	want := types.WaitingForUserData{QuestionID: agent.IdleWaitID, State: "ended", Result: "answered", WaitedMS: (2 * time.Hour).Milliseconds()}
	if wait != want {
		t.Errorf("wait = %+v, want %+v", wait, want)
	}
}
