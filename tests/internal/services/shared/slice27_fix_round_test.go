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
	"harness_cli/internal/apperrors/verifyerrors"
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
		data, err := json.Marshal(types.AssistantTextData{Text: "answer text"})
		if err != nil {
			return types.AgentRunResult{}, err
		}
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

// M2: judge answer text resets the timer, and time limits are recomputed after saved/refusal fallback to low.
type slice27BlockingByLevelCore struct {
	requests []types.AgentRunRequest
	blockLow bool
}

func (core *slice27BlockingByLevelCore) Run(ctx context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	if request.ThinkingLevel == "off" {
		return types.AgentRunResult{}, errors.New("HTTP 400: thinking off is not supported by this model")
	}
	if core.blockLow {
		<-ctx.Done()
		return types.AgentRunResult{}, ctx.Err()
	}
	return types.AgentRunResult{StopReason: "completed", SessionID: "sess"}, nil
}
func (core *slice27BlockingByLevelCore) Fork(context.Context, string) (string, error) { return "", nil }

// slice27TickJudge notifies answer text while running, like a judge streaming answer text.
type slice27TickJudge struct{}

func (judge *slice27TickJudge) Judge(ctx context.Context, _ types.JudgeRequest) (types.JudgeResult, error) {
	for tick := 0; tick < 9; tick++ {
		select {
		case <-ctx.Done():
			return types.JudgeResult{}, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
		shared.NotifyAssistantText(ctx)
	}
	return types.JudgeResult{VerdictJSON: json.RawMessage(`{"ok":true}`)}, nil
}

// slice27BlockingJudge blocks low attempts until the context ends, refusing off.
type slice27BlockingLowJudge struct{ requests []types.JudgeRequest }

func (judge *slice27BlockingLowJudge) Judge(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	judge.requests = append(judge.requests, request)
	if request.ThinkingLevel == "off" {
		return types.JudgeResult{}, verifyerrors.NewErrThinkingLevelRefused("core", errors.New("HTTP 400: thinking off is not supported"))
	}
	<-ctx.Done()
	return types.JudgeResult{}, ctx.Err()
}

func TestSlice27FixJudgeAnswerTextResetsTimeoutAndFallbackTimeLimitsRecompute(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	if err := phaseService.SetDifficulty(sharedmodels.ComplexityScore{Number: 2, SetBy: sharedmodels.ComplexitySetByForge}); err != nil {
		t.Fatalf("SetDifficulty: %v", err)
	}
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 30*time.Millisecond)
	wrapped := shared.NewThinkingFallbackJudge(&slice27TickJudge{}, "m", &testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService, testutil.DiscardLogger())
	if _, err := wrapped.Judge(ctx, types.JudgeRequest{RunID: "run-tick-judge", Role: types.ModelRoleSpecReview, Model: "m", ThinkingLevel: "medium"}); err != nil {
		t.Fatalf("expected judge answer text to reset the watchdog, got %v", err)
	}

	// Saved fallback off->low uses the low time limit, not off's: make low time out fast while off stays long.
	phase2, _ := newSharedTestPhaseService(t)
	if err := phase2.SetDifficulty(sharedmodels.ComplexityScore{Number: 2, SetBy: sharedmodels.ComplexitySetByForge}); err != nil {
		t.Fatalf("SetDifficulty: %v", err)
	}
	if _, err := phase2.RecordThinkingFallback("m", "low"); err != nil {
		t.Fatalf("RecordThinkingFallback: %v", err)
	}
	levelCtx := shared.WithThinkingTimeLimitOverrideForLevel(context.Background(), shared.ThinkingLevelLow, 20*time.Millisecond)
	core := &slice27BlockingByLevelCore{blockLow: true}
	_, err := shared.RunModelCall(levelCtx, core, types.AgentRunRequest{RunID: "run-saved", Model: "m"}, "intake",
		shared.ThinkingTaskForm, &testutil.RecordingEventSink{}, testutil.FixedClock(), phase2, testutil.DiscardLogger())
	var limitError *sharederrors.ErrThinkingLimitReached
	if !errors.As(err, &limitError) {
		t.Fatalf("expected low fallback to time out with ErrThinkingLimitReached, got %v", err)
	}
	if len(core.requests) != 2 || core.requests[0].ThinkingLevel != "low" || core.requests[1].ThinkingLevel != "low" {
		t.Errorf("expected two low attempts (original then smaller), got %+v", core.requests)
	}

	// Refusal fallback: off uses its limit; low uses the low limit and times out.
	phase3, _ := newSharedTestPhaseService(t)
	if err := phase3.SetDifficulty(sharedmodels.ComplexityScore{Number: 2, SetBy: sharedmodels.ComplexitySetByForge}); err != nil {
		t.Fatalf("SetDifficulty: %v", err)
	}
	refusalCore := &slice27BlockingByLevelCore{blockLow: true}
	refusalCtx := shared.WithThinkingTimeLimitOverrideForLevel(shared.WithThinkingTimeLimitOverrideForLevel(context.Background(), shared.ThinkingLevelOff, 500*time.Millisecond), shared.ThinkingLevelLow, 20*time.Millisecond)
	_, err = shared.RunModelCall(refusalCtx, refusalCore, types.AgentRunRequest{RunID: "run-refuse-fb", Model: "m2"}, "intake",
		shared.ThinkingTaskForm, &testutil.RecordingEventSink{}, testutil.FixedClock(), phase3, testutil.DiscardLogger())
	if !errors.As(err, &limitError) {
		t.Fatalf("expected low retry to time out, got %v", err)
	}
	if len(refusalCore.requests) != 3 || refusalCore.requests[0].ThinkingLevel != "off" || refusalCore.requests[1].ThinkingLevel != "low" || refusalCore.requests[2].ThinkingLevel != "low" {
		t.Errorf("expected off then two low attempts, got %+v", refusalCore.requests)
	}

	// Judge refusal fallback recomputes the low time limit too.
	judgePhase, _ := newSharedTestPhaseService(t)
	if err := judgePhase.SetDifficulty(sharedmodels.ComplexityScore{Number: 2, SetBy: sharedmodels.ComplexitySetByForge}); err != nil {
		t.Fatalf("SetDifficulty: %v", err)
	}
	deadlineJudge := &slice27BlockingLowJudge{}
	judgeWrapped := shared.NewThinkingFallbackJudge(deadlineJudge, "m", &testutil.RecordingEventSink{}, testutil.FixedClock(), judgePhase, testutil.DiscardLogger())
	_, err = judgeWrapped.Judge(refusalCtx, types.JudgeRequest{RunID: "run-judge-fb", Role: "spec_review", Model: "m", ThinkingLevel: "off"})
	if !errors.As(err, &limitError) {
		t.Fatalf("expected judge low attempt to time out, got %v", err)
	}
	if len(deadlineJudge.requests) != 3 || deadlineJudge.requests[1].ThinkingLevel != "low" || deadlineJudge.requests[2].ThinkingLevel != "low" {
		t.Errorf("expected judge off then two low attempts, got %+v", deadlineJudge.requests)
	}
}
