package judgeadapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Needs judgeadapters.NewEventEmittingJudgeAdapter, NewCoreJudgeAdapter, JudgeRequest.Role and
// ModelCallData (feature 012, slice 2).

// programmedJudge answers every call with one fixed result or error.
type programmedJudge struct {
	result types.JudgeResult
	err    error
	calls  int
}

// Judge counts the call and returns the programmed answer.
func (judge *programmedJudge) Judge(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	judge.calls++
	return judge.result, judge.err
}

// modelCallsOf decodes the model_call events of a sink.
func modelCallsOf(t *testing.T, sink *testutil.RecordingEventSink) []types.ModelCallData {
	t.Helper()
	calls := []types.ModelCallData{}
	for _, event := range sink.Events {
		if event.Type != eventadapters.EventTypeModelCall {
			continue
		}
		var data types.ModelCallData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("event data is not ModelCallData: %s", event.Data)
		}
		calls = append(calls, data)
	}
	return calls
}

// slowClock moves 800 ms on every call, so a call that reads it twice takes 800 ms.
func slowClock() func() time.Time {
	current := testutil.FixedTime
	return func() time.Time {
		returned := current
		current = current.Add(800 * time.Millisecond)
		return returned
	}
}

// T3 (S08-018): a judge call that works gives exactly one model_call with role, provider, model, tokens, time and cost.
func TestEventEmittingJudgeSendsOneModelCallForASuccessfulCall(t *testing.T) {
	cost := 0.0123
	inner := &programmedJudge{result: types.JudgeResult{
		VerdictJSON: json.RawMessage(`{"score":1}`), ModelFamily: "anthropic",
		Usage: types.Usage{Model: "claude-sonnet-5-5", InputTokens: 100, OutputTokens: 40, ThinkingTokens: 15, CostUSD: cost, CostSource: types.CostSourceOpenRouterCost},
	}}
	sink := &testutil.RecordingEventSink{}
	judge := judgeadapters.NewEventEmittingJudgeAdapter(inner, "core", sink, slowClock())
	request := codexJudgeValidRequest()
	request.Role = "spec_review"
	request.ThinkingLevel = "medium"

	result, err := judge.Judge(context.Background(), request)

	if err != nil || !reflect.DeepEqual(result, inner.result) {
		t.Fatalf("expected the inner result unchanged, got %+v, %v", result, err)
	}
	calls := modelCallsOf(t, sink)
	if len(calls) != 1 || len(sink.Events) != 1 {
		t.Fatalf("expected exactly one model_call and no other event, got %+v", sink.Events)
	}
	call := calls[0]
	if call.Role != "spec_review" || call.Provider != "core" || call.Model != "claude-sonnet-5-5" || call.Result != eventadapters.ModelCallResultOK {
		t.Errorf("unexpected role, provider, model or result: %+v", call)
	}
	if call.InputTokens != 100 || call.OutputTokens != 40 || fmt.Sprint(call.ThinkingTokens) != "15" || call.DurationMS != 800 {
		t.Errorf("expected 100/40 tokens, 15 thinking tokens and 800 ms, got %+v", call)
	}
	if call.CostUSD == nil || *call.CostUSD != cost || call.CostSource != types.CostSourceOpenRouterCost {
		t.Errorf("expected the known cost and its source, got %+v", call)
	}
	if call.ThinkingLevel != "medium" {
		t.Errorf("expected the judge model_call level medium, got %q", call.ThinkingLevel)
	}
	if sink.Events[0].RunID != request.RunID {
		t.Errorf("expected the request's run id, got %q", sink.Events[0].RunID)
	}
}

// T3: a judge call that fails still gives exactly one model_call, with the result error; the error is unchanged.
func TestEventEmittingJudgeSendsOneModelCallForAFailedCall(t *testing.T) {
	failure := errors.New("the judge crashed")
	inner := &programmedJudge{err: failure}
	sink := &testutil.RecordingEventSink{}
	judge := judgeadapters.NewEventEmittingJudgeAdapter(inner, "codex", sink, testutil.FixedClock())

	_, err := judge.Judge(context.Background(), codexJudgeValidRequest())

	if !errors.Is(err, failure) {
		t.Errorf("expected the inner error unchanged, got %v", err)
	}
	calls := modelCallsOf(t, sink)
	if len(calls) != 1 || calls[0].Result != eventadapters.ModelCallResultError || calls[0].Provider != "codex" {
		t.Errorf("expected one model_call with result error, got %+v", calls)
	}
	if calls[0].CostUSD != nil {
		t.Errorf("a failed call has no known cost, got %v", *calls[0].CostUSD)
	}
}

// T5: tokens without a known price give cost null and the source unknown, never a cost of 0.
func TestEventEmittingJudgeNeverReportsAnUnknownCostAsZero(t *testing.T) {
	inner := &programmedJudge{result: types.JudgeResult{
		VerdictJSON: json.RawMessage(`{}`), Usage: types.Usage{Model: "gpt-x", InputTokens: 500, OutputTokens: 100, CostSource: types.CostSourceUnknown},
	}}
	sink := &testutil.RecordingEventSink{}
	judge := judgeadapters.NewEventEmittingJudgeAdapter(inner, "codex", sink, testutil.FixedClock())

	_, err := judge.Judge(context.Background(), codexJudgeValidRequest())

	calls := modelCallsOf(t, sink)
	if err != nil || len(calls) != 1 {
		t.Fatalf("expected one model_call, got %+v, %v", calls, err)
	}
	if calls[0].CostUSD != nil || calls[0].CostSource != types.CostSourceUnknown {
		t.Errorf("expected cost null and source unknown, got %+v", calls[0])
	}
	if calls[0].InputTokens != 500 || calls[0].OutputTokens != 100 {
		t.Errorf("expected the tokens to be counted, got %+v", calls[0])
	}
	if len(sink.Events) != 1 || !strings.Contains(string(sink.Events[0].Data), `"cost_usd":null`) {
		t.Errorf("expected cost_usd null in the saved data, got %s", sink.Events[0].Data)
	}
}

// T3: a sink that fails never fails the judgement.
func TestEventEmittingJudgeIgnoresAFailingSink(t *testing.T) {
	inner := &programmedJudge{result: types.JudgeResult{VerdictJSON: json.RawMessage(`{"score":1}`)}}
	sink := &testutil.RecordingEventSink{FailOnCall: 1}
	judge := judgeadapters.NewEventEmittingJudgeAdapter(inner, "core", sink, testutil.FixedClock())

	result, err := judge.Judge(context.Background(), codexJudgeValidRequest())

	if err != nil || string(result.VerdictJSON) != `{"score":1}` {
		t.Errorf("expected the verdict although the event was not saved, got %+v, %v", result, err)
	}
}

// T3: a judge asked twice gives two model_call events, one per call.
func TestEventEmittingJudgeSendsOneModelCallPerCall(t *testing.T) {
	inner := &programmedJudge{result: types.JudgeResult{VerdictJSON: json.RawMessage(`{}`)}}
	sink := &testutil.RecordingEventSink{}
	judge := judgeadapters.NewEventEmittingJudgeAdapter(inner, "core", sink, testutil.FixedClock())

	_, _ = judge.Judge(context.Background(), codexJudgeValidRequest())
	_, _ = judge.Judge(context.Background(), codexJudgeValidRequest())

	if calls := modelCallsOf(t, sink); len(calls) != 2 || inner.calls != 2 {
		t.Errorf("expected two model_call events for two calls, got %d (inner calls %d)", len(calls), inner.calls)
	}
}

// emittingCore sends one event into the sink it is given, then completes with a verdict.
type emittingCore struct {
	sinkSeen types.EventSink
	requests []types.AgentRunRequest
}

// Run sends an assistant_text event to the sink and returns a completed verdict.
func (core *emittingCore) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	core.sinkSeen = sink
	core.requests = append(core.requests, request)
	event, err := eventadapters.NewEvent(request.RunID, eventadapters.EventTypeAssistantText, types.AssistantTextData{Text: "judging"})
	if err != nil {
		return types.AgentRunResult{}, err
	}
	if err := sink.Emit(event); err != nil {
		return types.AgentRunResult{}, err
	}
	return codexJudgeCompletedResult(`{"score":3}`), nil
}

// Fork is never used by a judge.
func (core *emittingCore) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", nil
}

// T3 (S08-024): the core judge hands the sink it was given to the core, instead of a sink that drops everything.
func TestCoreJudgeWithASinkPassesItToTheCore(t *testing.T) {
	core := &emittingCore{}
	sink := &testutil.RecordingEventSink{}
	judge := judgeadapters.NewCoreJudgeAdapter(core, codexJudgeProfile(), sink)

	_, err := judge.Judge(context.Background(), codexJudgeValidRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(sink.Events) != 2 || sink.Events[0].Type != eventadapters.EventTypeAssistantText ||
		sink.Events[1].Type != eventadapters.EventTypeModelCall {
		t.Errorf("expected the core's event and one model_call in the sink, got %+v", sink.Events)
	}
}

// T3: the judge's prompt and request are the same with a sink, with a role and without: judges see nothing new.
func TestJudgesSeeNothingNewInTheirPrompt(t *testing.T) {
	plainCore := &emittingCore{}
	sinkedCore := &emittingCore{}
	plainJudge := judgeadapters.NewCoreJudgeAdapter(plainCore, codexJudgeProfile(), &testutil.RecordingEventSink{})
	sinkedJudge := judgeadapters.NewEventEmittingJudgeAdapter(
		judgeadapters.NewCoreJudgeAdapter(sinkedCore, codexJudgeProfile(), &testutil.RecordingEventSink{}), "core", &testutil.RecordingEventSink{}, testutil.FixedClock())
	plainRequest := codexJudgeValidRequest()
	sinkedRequest := codexJudgeValidRequest()
	sinkedRequest.Role = "holistic_judge"

	_, plainError := plainJudge.Judge(context.Background(), plainRequest)
	_, sinkedError := sinkedJudge.Judge(context.Background(), sinkedRequest)

	if plainError != nil || sinkedError != nil {
		t.Fatalf("expected no errors, got %v and %v", plainError, sinkedError)
	}
	plainPrompt, sinkedPrompt := plainCore.requests[0].Prompt, sinkedCore.requests[0].Prompt
	if plainPrompt != sinkedPrompt {
		t.Errorf("the prompt changed:\n%s\nvs\n%s", plainPrompt, sinkedPrompt)
	}
	if plainCore.requests[0].SystemPrompt != sinkedCore.requests[0].SystemPrompt {
		t.Error("the system prompt changed")
	}
	if strings.Contains(sinkedPrompt, "holistic_judge") || strings.Contains(sinkedPrompt, "model_call") {
		t.Errorf("the role or an event name leaked into the prompt: %s", sinkedPrompt)
	}
}
