package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/requests"
	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// newAgentWithRecordedWaits builds an agent that writes down how long it would wait before each retry instead of
// waiting. The sink may be nil.
func newAgentWithRecordedWaits(chatClient *testutil.FakeChatClient, sink types.EventSink) (types.AgentService, *[]time.Duration) {
	waits := &[]time.Duration{}
	service := agent.NewAgentServiceWithRetryWait(types.AgentDependencies{
		ChatClient: chatClient, Tools: agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{}),
		Logger: testutil.DiscardLogger(), Memory: newMemoryFixture().service, CurrentTime: testutil.FixedClock(),
		EventSink: sink, EventRunID: func() string { return "run-chat" },
	}, func(ctx context.Context, wait time.Duration) bool {
		*waits = append(*waits, wait)
		return ctx.Err() == nil
	})
	return service, waits
}

// failuresThenDone is a script of failed calls and then the answer "done".
func failuresThenDone(failures ...error) []testutil.ScriptedChatCall {
	script := []testutil.ScriptedChatCall{}
	for _, failure := range failures {
		script = append(script, testutil.ScriptedChatCall{Err: failure})
	}
	return append(script, testutil.ScriptedChatCall{Response: testutil.AssistantText("done")})
}

// The trial run: "http2: timeout awaiting response headers" from OpenRouter ended the whole forge session. A
// moment's failure before anything streamed is now tried again; a lasting or non-transient failure still fails.
// 013 AL-2, MS-3, RE-1 added the errors inside a stream and more kinds of broken connections.
func TestRunTurnTriesAgainWhenTheModelCallFailsForAMoment(t *testing.T) {
	statusError := func(statusCode int) error {
		return &openrouteradapters.ChatStatusError{StatusCode: statusCode, Body: "busy"}
	}
	testCases := []struct {
		name      string
		failure   error
		wantError bool
	}{
		{name: "one 503 then an answer", failure: statusError(503)},
		{name: "a header timeout then an answer", failure: errors.New(`Post "https://openrouter.ai/api/v1/chat/completions": http2: timeout awaiting response headers`)},
		{name: "a 400 is not tried again", failure: statusError(400), wantError: true},
		{name: "a 408", failure: statusError(408)},
		{name: "a 429", failure: statusError(429)},
		{name: "a 520", failure: statusError(520)},
		{name: "a 529", failure: statusError(529)},
		{name: "a 501 says that it never works", failure: statusError(501), wantError: true},
		{name: "a 429 inside the stream", failure: &openrouteradapters.ChatStreamError{Message: "slow down", Code: 429}},
		{name: "a 502 inside the stream", failure: &openrouteradapters.ChatStreamError{Message: "Provider returned error", Code: 502}},
		{name: "a stream that ended early", failure: &openrouteradapters.ChatStreamError{Message: "ended", EndedEarly: true}},
		{name: "a 400 inside the stream", failure: &openrouteradapters.ChatStreamError{Message: "bad", Code: 400}, wantError: true},
		{name: "a stream error without a code, such as an unsafe address", failure: &openrouteradapters.ChatStreamError{Message: "unsafe"}, wantError: true},
		{name: "a silent stream", failure: &openrouteradapters.ChatIdleError{IdleLimit: time.Minute}},
		{name: "a refused connection", failure: &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}},
		{name: "a name that is not found, as after waking up", failure: &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", IsNotFound: true}}},
		{name: "a connection closed before the answer", failure: io.EOF},
		{name: "an HTTP/2 stream that is reset before the answer", failure: errors.New(`Post "https://openrouter.ai/api/v1/chat/completions": stream error: stream ID 1; INTERNAL_ERROR; received from peer`)},
		{name: "an HTTP/2 connection that is lost", failure: errors.New(`Post "https://openrouter.ai/api/v1/chat/completions": http2: client connection lost`)},
		{name: "an HTTP/2 server that goes away", failure: errors.New(`Post "https://openrouter.ai/api/v1/chat/completions": http2: Transport received GOAWAY from server ErrCode:INTERNAL_ERROR`)},
		{name: "an HTTP/2 server that goes away and closes", failure: errors.New(`Post "https://openrouter.ai/api/v1/chat/completions": http2: server sent GOAWAY and closed the connection; LastStreamID=1, ErrCode=NO_ERROR, debug=""`)},
		{name: "a write on a dead connection", failure: &net.OpError{Op: "write", Err: syscall.EPIPE}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Script: failuresThenDone(testCase.failure)}
			service, waits := newAgentWithRecordedWaits(chatClient, nil)

			err := service.RunTurn(context.Background(), service.NewSession("m"), "hello", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			if (err != nil) != testCase.wantError {
				t.Fatalf("RunTurn() error = %v, want error: %v", err, testCase.wantError)
			}
			if !testCase.wantError && (len(chatClient.Requests) != 2 || !slices.Equal(*waits, []time.Duration{time.Second})) {
				t.Errorf("model calls = %d, waits = %v; want the failed call and one retry after 1 s", len(chatClient.Requests), *waits)
			}
			if testCase.wantError && len(chatClient.Requests) != 1 {
				t.Errorf("model calls = %d, want no retry", len(chatClient.Requests))
			}
		})
	}
}

// 013 AL-2 (changes D167 (4) of feature 012): a lost try that showed only reasoning is made again. The person reads that
// it was lost, and its reasoning is not in the conversation the next try gets.
func TestRunTurnTriesAgainWhenOnlyReasoningArrived(t *testing.T) {
	lostTry := testutil.ScriptedChatCall{Deltas: []types.ChatDelta{{ReasoningText: "Let me think"}},
		Err: &openrouteradapters.ChatStreamError{Message: "the connection broke", EndedEarly: true}}
	busy := testutil.ScriptedChatCall{Err: &openrouteradapters.ChatStatusError{StatusCode: 503, Body: "busy"}}
	goodTry := testutil.ScriptedChatCall{Deltas: []types.ChatDelta{{ReasoningText: "Again"}, {ContentText: "done"}}, Response: testutil.AssistantText("done")}
	retryNotice := func(wait string) string {
		return "The connection to the model was lost while it was thinking. Forge asks again in " + wait + "."
	}
	testCases := []struct {
		name        string
		script      []testutil.ScriptedChatCall
		wantNotices []string
		wantEvents  []string
		wantError   bool
	}{
		{name: "one lost try", script: []testutil.ScriptedChatCall{lostTry, goodTry}, wantNotices: []string{retryNotice("1 s")},
			wantEvents: []string{"reasoning:Let me think", "reasoning:Again", "text:done", "model-call-finished"}},
		{name: "a refused try showed nothing, so it says nothing", script: []testutil.ScriptedChatCall{lostTry, busy, goodTry},
			wantNotices: []string{retryNotice("1 s")},
			wantEvents:  []string{"reasoning:Let me think", "reasoning:Again", "text:done", "model-call-finished"}},
		{name: "four lost tries are the end", script: []testutil.ScriptedChatCall{lostTry, lostTry, lostTry, lostTry}, wantError: true,
			wantNotices: []string{retryNotice("1 s"), retryNotice("3 s"), retryNotice("10 s")},
			wantEvents: []string{"reasoning:Let me think", "reasoning:Let me think", "reasoning:Let me think", "reasoning:Let me think",
				"model-call-finished"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Script: testCase.script}
			sink := &testutil.RecordingEventSink{}
			service, _ := newAgentWithRecordedWaits(chatClient, sink)
			session := service.NewSession("m")
			observer := &recordingObserver{}

			err := service.RunTurn(context.Background(), session, "hello", &testutil.FakeQuestionPrompter{}, observer)

			if (err != nil) != testCase.wantError || len(chatClient.Requests) != len(testCase.script) {
				t.Fatalf("error = %v after %d calls, want %d calls and an error: %v", err, len(chatClient.Requests), len(testCase.script), testCase.wantError)
			}
			if notices := noticesIn(t, sink.Events); !slices.Equal(notices, testCase.wantNotices) {
				t.Errorf("notices = %q, want %q", notices, testCase.wantNotices)
			}
			if !slices.Equal(observer.events, testCase.wantEvents) {
				t.Errorf("the screen heard %q, want %q", observer.events, testCase.wantEvents)
			}
			firstRequest, lastRequest := chatClient.Requests[0], chatClient.Requests[len(chatClient.Requests)-1]
			if !reflect.DeepEqual(firstRequest, lastRequest) {
				t.Errorf("the last try sent %+v, want the same request as the first: %+v", lastRequest, firstRequest)
			}
		})
	}
}

// noticesIn returns the text of every line that Forge itself said to the person.
func noticesIn(t *testing.T, events []types.Event) []string {
	t.Helper()
	notices := []string{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeAssistantText {
			continue
		}
		var data types.AssistantTextData
		if err := json.Unmarshal(event.Data, &data); err != nil || !data.Notice {
			t.Fatalf("event data = %s (%v), want a notice", event.Data, err)
		}
		notices = append(notices, data.Text)
	}
	return notices
}

// D167 (4) of feature 012, what is left of it: once the answer or a tool call began, the call is never made again.
func TestRunTurnNeverRepeatsACallWhoseAnswerBegan(t *testing.T) {
	for name, deltas := range map[string][]types.ChatDelta{
		"answer text":                 {{ContentText: "Half"}},
		"answer text after reasoning": {{ReasoningText: "Let me think"}, {ContentText: "Half"}},
		"a piece of a tool call":      {{ReasoningText: "Let me think"}, {HasToolCallPiece: true}},
	} {
		t.Run(name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
				{Deltas: deltas, Err: &openrouteradapters.ChatStreamError{Message: "Provider returned error", Code: 502}}}}
			sink := &testutil.RecordingEventSink{}
			service, _ := newAgentWithRecordedWaits(chatClient, sink)

			err := service.RunTurn(context.Background(), service.NewSession("m"), "hello", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			if err == nil || len(chatClient.Requests) != 1 || len(noticesIn(t, sink.Events)) != 0 {
				t.Errorf("error = %v, model calls = %d; want one call, its error and no notice", err, len(chatClient.Requests))
			}
		})
	}
}

// 013 AL-2: the cost of a lost try counts when OpenRouter named it. Without one the session's cost is unknown, never $0.
func TestATryLostWhileThinkingCountsInTheSessionUsage(t *testing.T) {
	goodAnswer := testutil.AssistantText("done")
	goodAnswer.Usage = types.ChatUsage{PromptTokens: 100, CompletionTokens: 5, CostUSD: 0.5}
	testCases := []struct {
		name      string
		lostUsage types.ChatUsage
		want      types.SessionUsage
	}{
		{"named before the break", types.ChatUsage{PromptTokens: 10, CompletionTokens: 2, CostUSD: 0.25},
			types.SessionUsage{PromptTokens: 110, CompletionTokens: 7, CostUSD: 0.75}},
		{"never named", types.ChatUsage{CostIsUnknown: true},
			types.SessionUsage{PromptTokens: 100, CompletionTokens: 5, CostUSD: 0.5, HasUnknownCost: true}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service, _ := newAgentWithRecordedWaits(&testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
				{Deltas: []types.ChatDelta{{ReasoningText: "hm"}}, Response: types.ChatResponse{Usage: testCase.lostUsage},
					Err: &openrouteradapters.ChatStreamError{EndedEarly: true}},
				{Response: goodAnswer}}}, nil)
			session := service.NewSession("m")

			err := service.RunTurn(context.Background(), session, "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			if err != nil || !reflect.DeepEqual(session.Usage, testCase.want) {
				t.Errorf("error = %v, usage = %+v; want %+v", err, session.Usage, testCase.want)
			}
		})
	}
}

// 013 AL-2: Esc while Forge waits after a try that was lost while thinking ends the turn at once, without another call.
func TestRunTurnCancelledAfterALostTryStopsAtOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Deltas: []types.ChatDelta{{ReasoningText: "secret thought"}}, Err: &openrouteradapters.ChatStreamError{EndedEarly: true}}}}
	service := agent.NewAgentServiceWithRetryWait(types.AgentDependencies{
		ChatClient: chatClient, Tools: agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{}),
		Logger: testutil.DiscardLogger(),
	}, func(ctx context.Context, _ time.Duration) bool {
		cancel() // the person presses Esc during the wait
		return ctx.Err() == nil
	})
	session := service.NewSession("m")

	err := service.RunTurn(ctx, session, "hello", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var cancelled *agenterrors.ErrAgentTurnCancelled
	if !errors.As(err, &cancelled) || len(chatClient.Requests) != 1 {
		t.Errorf("error = %v after %d calls, want ErrAgentTurnCancelled after 1", err, len(chatClient.Requests))
	}
	if last := session.Messages[len(session.Messages)-1]; last.Content != agent.InterruptedTurnNote || last.ReasoningDetails != nil {
		t.Errorf("last message = %+v, want only the note about the interruption", last)
	}
}

// 013 RE-3: Forge waits the longer of its own time and the time the server asks for, but never more than a minute.
func TestRunTurnWaitsAsLongAsTheServerAsks(t *testing.T) {
	busyFor := func(retryAfter time.Duration) error {
		return &openrouteradapters.ChatStatusError{StatusCode: 429, Body: "busy", RetryAfter: retryAfter}
	}
	testCases := []struct {
		name      string
		failures  []error
		wantWaits []time.Duration
		wantError string
	}{
		{name: "no time from the server", failures: []error{busyFor(0), busyFor(0), busyFor(0)},
			wantWaits: []time.Duration{time.Second, 3 * time.Second, 10 * time.Second}},
		{name: "a longer and a shorter time", failures: []error{busyFor(20 * time.Second), busyFor(time.Second)},
			wantWaits: []time.Duration{20 * time.Second, 3 * time.Second}},
		{name: "exactly one minute", failures: []error{busyFor(time.Minute)}, wantWaits: []time.Duration{time.Minute}},
		{name: "ten minutes are too long to wait", failures: []error{busyFor(10 * time.Minute)}, wantError: `Wait about 10 minutes, then type "continue"`},
		{name: "a bit over a minute is rounded up", failures: []error{busyFor(61 * time.Second)}, wantError: "about 2 minutes"},
		{name: "four failures", failures: []error{busyFor(0), busyFor(0), busyFor(0), busyFor(0)},
			wantWaits: []time.Duration{time.Second, 3 * time.Second, 10 * time.Second}, wantError: "HTTP 429"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Script: failuresThenDone(testCase.failures...)}
			service, waits := newAgentWithRecordedWaits(chatClient, nil)

			err := service.RunTurn(context.Background(), service.NewSession("m"), "hello", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

			if !slices.Equal(*waits, testCase.wantWaits) || len(chatClient.Requests) != len(testCase.wantWaits)+1 {
				t.Errorf("waits = %v in %d calls, want %v", *waits, len(chatClient.Requests), testCase.wantWaits)
			}
			if testCase.wantError == "" && err != nil {
				t.Errorf("RunTurn() error = %v", err)
			}
			if testCase.wantError != "" && (err == nil || !strings.Contains(err.Error(), testCase.wantError)) {
				t.Errorf("RunTurn() error = %v, want %q in it", err, testCase.wantError)
			}
		})
	}
}

// Esc ends a long wait at once. This is the only test with the real wait; the others only write the waits down.
func TestRunTurnCancelledDuringTheWaitStopsAtOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	busyForAMinute := testutil.ScriptedChatCall{Err: &openrouteradapters.ChatStatusError{StatusCode: 429, Body: "busy", RetryAfter: time.Minute}}
	chatClient := &testutil.FakeChatClient{Fallback: &busyForAMinute,
		BeforeAnswer: func(int) { time.AfterFunc(50*time.Millisecond, cancel) }}
	service := newTestAgent(chatClient, t.TempDir())
	startedAt := time.Now()

	err := service.RunTurn(ctx, service.NewSession("m"), "hello", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	var cancelled *agenterrors.ErrAgentTurnCancelled
	if !errors.As(err, &cancelled) || len(chatClient.Requests) != 1 {
		t.Errorf("error = %v after %d calls, want ErrAgentTurnCancelled after 1", err, len(chatClient.Requests))
	}
	if waited := time.Since(startedAt); waited > 10*time.Second {
		t.Errorf("the turn ended after %s, want it to end when it is cancelled", waited)
	}
}

// 013 RE-4: the summary and the reflection are tried again after a short failure, also when text already arrived,
// because the person sees none of it. Each try is one model_call event.
func TestChatHelperCallsAreTriedAgainAfterAShortFailure(t *testing.T) {
	halfAnswer := testutil.ScriptedChatCall{Deltas: []types.ChatDelta{{ContentText: "half"}}, Err: &openrouteradapters.ChatStreamError{EndedEarly: true}}
	goodAnswer := testutil.ScriptedChatCall{Response: testutil.AssistantText(`{"session_summary": "done", "memory_operations": []}`)}
	busy := testutil.ScriptedChatCall{Err: &openrouteradapters.ChatStatusError{StatusCode: 503, Body: "busy"}}
	helpers := map[string]func(service types.AgentService, session *types.Session) error{
		types.ModelRoleChatSummary: func(service types.AgentService, session *types.Session) error {
			_, err := service.CompactSession(context.Background(), session, requests.CompactConversationRequest{})
			return err
		},
		types.ModelRoleChatReflection: func(service types.AgentService, session *types.Session) error {
			_, err := service.ReflectOnSession(context.Background(), session, approveAll())
			return err
		},
	}
	for role, callHelper := range helpers {
		t.Run(role, func(t *testing.T) {
			sink := &testutil.RecordingEventSink{}
			service, waits := newAgentWithRecordedWaits(&testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{busy, halfAnswer, goodAnswer}}, sink)
			session := sessionWithTwoRequests()

			err := callHelper(service, session)

			if err != nil || !slices.Equal(*waits, []time.Duration{time.Second, 3 * time.Second}) {
				t.Fatalf("error = %v, waits = %v; want success on the third try", err, *waits)
			}
			if role == types.ModelRoleChatSummary && session.CompactionCount != 1 {
				t.Errorf("compactions = %d, want 1", session.CompactionCount)
			}
			modelCalls, _ := testutil.SplitModelCalls(t, sink.Events)
			results := []string{}
			for _, modelCall := range modelCalls {
				if modelCall.Role != role || modelCall.ThinkingLevel != "off" {
					t.Errorf("model call = %+v, want role %s with thinking off", modelCall, role)
				}
				results = append(results, modelCall.Result)
			}
			want := []string{eventadapters.ModelCallResultError, eventadapters.ModelCallResultError, eventadapters.ModelCallResultOK}
			if !slices.Equal(results, want) {
				t.Errorf("model_call results = %v, want one event per try: %v", results, want)
			}
		})
	}
}

// 013 RE-4: a turn whose summary fails once for a moment still gets the summary.
func TestRunTurnTriesTheSummaryAgainAfterAShortFailure(t *testing.T) {
	busy := testutil.ScriptedChatCall{Err: &openrouteradapters.ChatStatusError{StatusCode: 503, Body: "busy"}}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		busy, {Response: testutil.AssistantText("the summary")}, {Response: testutil.AssistantText("done")}}}
	service, _ := newAgentWithRecordedWaits(chatClient, nil)
	session := sessionWithTwoRequests()
	session.LastPromptTokens = 1000000

	err := service.RunTurn(context.Background(), session, "go on", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err != nil || session.CompactionCount != 1 || len(chatClient.Requests) != 3 {
		t.Fatalf("error = %v, compactions = %d, model calls = %d; want 503, summary, answer", err, session.CompactionCount, len(chatClient.Requests))
	}
}

// 013 OB-2: the event of a call says why it failed and why the model stopped.
func TestModelCallEventNamesTheErrorAndTheFinishReason(t *testing.T) {
	sink := &testutil.RecordingEventSink{}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		endedBecause("tool_calls", testutil.AssistantToolCall("call_1", "read_project_file", `{"path":"x"}`)),
		{Err: &openrouteradapters.ChatStatusError{StatusCode: 400, Body: `{"error":{"message":"maximum context length is 128000 tokens"}}`}},
	}}
	service, _ := newAgentWithRecordedWaits(chatClient, sink)

	err := service.RunTurn(context.Background(), service.NewSession("m"), "go", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	modelCalls, _ := testutil.SplitModelCalls(t, sink.Events)
	if err == nil || len(modelCalls) != 2 {
		t.Fatalf("error = %v, model calls = %+v; want an answer and a failure", err, modelCalls)
	}
	if modelCalls[0].FinishReason != "tool_calls" || modelCalls[0].Error != "" {
		t.Errorf("first call = %+v, want the finish reason and no error", modelCalls[0])
	}
	if !strings.Contains(modelCalls[1].Error, "HTTP 400") || !strings.Contains(modelCalls[1].Error, "maximum context length") {
		t.Errorf("second call = %+v, want its error", modelCalls[1])
	}
}
