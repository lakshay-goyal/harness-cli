package shared_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// slice27TickCore emits assistant_text events while it runs longer than the limit, like a model streaming answer text.
type slice27TickCore struct {
	requests []types.AgentRunRequest
}

func (core *slice27TickCore) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	deadline := time.Now().Add(90 * time.Millisecond)
	for tick := 0; tick < 9; tick++ {
		select {
		case <-ctx.Done():
			return types.AgentRunResult{}, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
		data, _ := json.Marshal(types.AssistantTextData{Text: "answer text"})
		if sink != nil {
			if err := sink.Emit(types.Event{Type: eventadapters.EventTypeAssistantText, Data: data}); err != nil {
				return types.AgentRunResult{}, err
			}
		}
	}
	_ = deadline
	return types.AgentRunResult{StopReason: "completed", SessionID: "sess-tick"}, nil
}
func (core *slice27TickCore) Fork(context.Context, string) (string, error) { return "", nil }

// Fix 1: streamed answer text resets the thinking timer, for thinking levels and for level off.
func TestSlice27FixAnswerTextResetsThinkingTimeout(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		task  string
		level shared.ThinkingLevel
	}{
		{"plan design thinking", shared.ThinkingTaskPlanDesign, shared.ThinkingLevelMedium},
		{"level off", shared.ThinkingTaskForm, shared.ThinkingLevelOff},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			phaseService, _ := newSharedTestPhaseService(t)
			if err := phaseService.SetDifficulty(sharedmodels.ComplexityScore{Number: 3, SetBy: sharedmodels.ComplexitySetByForge}); err != nil {
				t.Fatalf("SetDifficulty: %v", err)
			}
			core := &slice27TickCore{}
			sink := &testutil.RecordingEventSink{}
			ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 30*time.Millisecond)
			_, err := shared.RunModelCall(ctx, core, types.AgentRunRequest{RunID: "run-tick", Model: "m"}, "design",
				testCase.task, sink, testutil.FixedClock(), phaseService, testutil.DiscardLogger())
			if err != nil {
				t.Fatalf("streaming answer text must reset the limit, got %v", err)
			}
			if len(core.requests) != 1 {
				t.Errorf("expected one call with no retry, got %d", len(core.requests))
			}
			if len(sink.Events) == 0 {
				t.Errorf("expected the events to reach the original sink")
			}
		})
	}
}

// Fix 3: after off->low fallback the thinking token limit is recomputed for the new level.
func TestSlice27FixThinkingTokenLimitIsRecomputedAfterFallback(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	if err := phaseService.SetDifficulty(sharedmodels.ComplexityScore{Number: 3, SetBy: sharedmodels.ComplexitySetByForge}); err != nil {
		t.Fatalf("SetDifficulty: %v", err)
	}
	core := &t1ModelCallFakeCore{answer: func(request types.AgentRunRequest) (types.AgentRunResult, error) {
		if request.ThinkingLevel == "off" {
			return types.AgentRunResult{}, errors.New("HTTP 400: thinking off is not supported by this model")
		}
		return types.AgentRunResult{StopReason: "completed", SessionID: "sess", Usage: types.Usage{Model: request.Model}}, nil
	}}
	_, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-fb", Model: "qwen"}, "intake",
		shared.ThinkingTaskForm, &testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("RunModelCall: %v", err)
	}
	if len(core.requests) != 2 {
		t.Fatalf("expected off then low, got %d calls", len(core.requests))
	}
	if core.requests[0].ThinkingTokenLimit != 0 || core.requests[1].ThinkingTokenLimit != 4000 {
		t.Errorf("token limits = %d then %d, want 0 then 4000 after fallback for number 3", core.requests[0].ThinkingTokenLimit, core.requests[1].ThinkingTokenLimit)
	}
}

// slice27BlockingJudge blocks first, then answers, for judge thinking limit tests.
type slice27BlockingJudge struct {
	requests []types.JudgeRequest
	blockAll bool
}

func (judge *slice27BlockingJudge) Judge(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	judge.requests = append(judge.requests, request)
	if len(judge.requests) == 1 || judge.blockAll {
		<-ctx.Done()
		return types.JudgeResult{}, ctx.Err()
	}
	return types.JudgeResult{VerdictJSON: json.RawMessage(`{"ok":true}`), Usage: types.Usage{Model: request.Model}}, nil
}

// Fix 4: judge calls obey the thinking time limit, retry once with a smaller task, then stop typed.
func TestSlice27FixJudgeCallsUseThinkingLimitsAndSmallerRetry(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	if err := phaseService.SetDifficulty(sharedmodels.ComplexityScore{Number: 2, SetBy: sharedmodels.ComplexitySetByForge}); err != nil {
		t.Fatalf("SetDifficulty: %v", err)
	}
	judge := &slice27BlockingJudge{}
	wrapped := shared.NewThinkingFallbackJudge(judge, "model-a", &testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService, testutil.DiscardLogger())
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 20*time.Millisecond)
	request := types.JudgeRequest{RunID: "run-judge", Role: types.ModelRoleSpecReview, Model: "model-a", ThinkingLevel: string(shared.ThinkingLevelLow), TaskCard: "TASK: review_design: check the spec"}

	_, err := wrapped.Judge(ctx, request)
	if err != nil {
		t.Fatalf("expected the smaller judge retry to succeed, got %v", err)
	}
	if len(judge.requests) != 2 {
		t.Fatalf("expected two judge calls, got %d", len(judge.requests))
	}
	if !strings.HasPrefix(judge.requests[1].TaskCard, shared.SmallerTaskPromptLine) {
		t.Errorf("expected the smaller judge task on retry, got %q", judge.requests[1].TaskCard)
	}
	if judge.requests[0].ThinkingTokenLimit != 1000 || judge.requests[1].ThinkingTokenLimit != 1000 {
		t.Errorf("judge token limits = %d, %d; want 1000", judge.requests[0].ThinkingTokenLimit, judge.requests[1].ThinkingTokenLimit)
	}

	always := &slice27BlockingJudge{blockAll: true}
	wrappedAlways := shared.NewThinkingFallbackJudge(always, "model-a", &testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService, testutil.DiscardLogger())
	_, err = wrappedAlways.Judge(ctx, request)
	var limitError *sharederrors.ErrThinkingLimitReached
	if !errors.As(err, &limitError) {
		t.Fatalf("expected ErrThinkingLimitReached from judge, got %v", err)
	}
	if len(always.requests) != 2 {
		t.Errorf("expected no repeat and one smaller try, got %d", len(always.requests))
	}
}
