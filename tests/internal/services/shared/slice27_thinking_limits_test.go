package shared_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// slice27BlockingCore blocks until its context ends, like a model that thinks forever.
type slice27BlockingCore struct {
	requests []types.AgentRunRequest
	blockAll bool
}

func (core *slice27BlockingCore) Run(ctx context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	if len(core.requests) == 1 || core.blockAll {
		<-ctx.Done()
		return types.AgentRunResult{}, ctx.Err()
	}
	return types.AgentRunResult{StopReason: "completed", SessionID: "sess-small", Usage: types.Usage{Model: request.Model}}, nil
}

func (core *slice27BlockingCore) Fork(context.Context, string) (string, error) { return "", nil }

// T3: thinking token and time limits are exact for numbers 1..5 and level off uses number 1 limits.
func TestSlice27ThinkingLimitsTableExactBothSides(t *testing.T) {
	tokenLimits := []int{0, 1000, 4000, 8000, 16000}
	timeLimits := []int{20, 45, 90, 150, 240}
	for index := 0; index < 5; index++ {
		number := index + 1
		level := shared.ThinkingLevelMedium
		if got := shared.ThinkingTokenLimitFor(number, level); got != tokenLimits[index] {
			t.Errorf("number %d thinking tokens = %d, want %d", number, got, tokenLimits[index])
		}
		if got := shared.ThinkingTimeLimitSecondsFor(number, level); got != timeLimits[index] {
			t.Errorf("number %d time limit = %d, want %d", number, got, timeLimits[index])
		}
		if got := shared.ThinkingTokenLimitFor(number, shared.ThinkingLevelOff); got != tokenLimits[0] {
			t.Errorf("off number %d thinking tokens = %d, want number 1 limit %d", number, got, tokenLimits[0])
		}
		if got := shared.ThinkingTimeLimitSecondsFor(number, shared.ThinkingLevelOff); got != timeLimits[0] {
			t.Errorf("off number %d time limit = %d, want number 1 limit %d", number, got, timeLimits[0])
		}
	}
}

// T3: a model that thinks forever is cancelled at the limit, retried once with a smaller task at the same level.
func TestSlice27ModelThatThinksForeverStopsAtLimitAndRetriesSmallerTask(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	if err := phaseService.SetDifficulty(sharedmodels.ComplexityScore{Number: 3, SetBy: sharedmodels.ComplexitySetByForge}); err != nil {
		t.Fatalf("SetDifficulty: %v", err)
	}
	core := &slice27BlockingCore{}
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 20*time.Millisecond)
	sink := &testutil.RecordingEventSink{}

	_, err := shared.RunModelCall(ctx, core, types.AgentRunRequest{RunID: "run-1", Model: "m", MaxTurns: 5}, "design",
		shared.ThinkingTaskPlanDesign, sink, testutil.FixedClock(), phaseService, testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the smaller second try to succeed, got %v", err)
	}
	if len(core.requests) != 2 {
		t.Fatalf("expected exactly two calls (limit then one smaller try), got %d", len(core.requests))
	}
	if !strings.HasPrefix(core.requests[1].Prompt, shared.SmallerTaskPromptLine) || core.requests[1].MaxTurns != 1 {
		t.Errorf("expected the second try to be the smaller task with one turn, got prompt %q max turns %d", core.requests[1].Prompt, core.requests[1].MaxTurns)
	}
	if core.requests[0].ThinkingTokenLimit != 4000 || core.requests[1].ThinkingTokenLimit != 4000 {
		t.Errorf("expected both tries at the same level with 4000 thinking tokens, got %d and %d", core.requests[0].ThinkingTokenLimit, core.requests[1].ThinkingTokenLimit)
	}
	if core.requests[1].ThinkingLevel != core.requests[0].ThinkingLevel || core.requests[1].ThinkingLevel != "medium" {
		t.Errorf("expected the same level on the smaller retry, got %q and %q", core.requests[0].ThinkingLevel, core.requests[1].ThinkingLevel)
	}
}

// T3: when both tries reach the limit the call stops with a typed ErrThinkingLimitReached naming task and time.
func TestSlice27BothTriesAtLimitStopWithTypedThinkingError(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	core := &slice27BlockingCore{blockAll: true}
	ctx := shared.WithThinkingTimeLimitOverride(context.Background(), 15*time.Millisecond)

	_, err := shared.RunModelCall(ctx, core, types.AgentRunRequest{RunID: "run-2", Model: "m"}, "design",
		shared.ThinkingTaskPlanDesign, &testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService, testutil.DiscardLogger())

	var limitError *sharederrors.ErrThinkingLimitReached
	if !errors.As(err, &limitError) {
		t.Fatalf("expected ErrThinkingLimitReached, got %v", err)
	}
	if limitError.Task != shared.ThinkingTaskPlanDesign || limitError.LimitSeconds != 1 {
		t.Errorf("expected task and time in the error, got %+v", limitError)
	}
	if len(core.requests) != 2 {
		t.Errorf("expected no repeat of the same call and one smaller try, got %d calls", len(core.requests))
	}
	if !strings.Contains(strings.ToLower(err.Error()), "no answer") {
		t.Errorf("expected a clear stop message, got %q", err.Error())
	}
}

// T3: an empty answer with finish_reason length is the thinking error, not a format error.
func TestSlice27FinishReasonLengthEmptyAnswerIsThoughtTooLong(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	core := &t1ModelCallFakeCore{answer: func(request types.AgentRunRequest) (types.AgentRunResult, error) {
		return types.AgentRunResult{StopReason: "length", FinalText: "", Usage: types.Usage{Model: request.Model}}, nil
	}}
	_, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-length", Model: "m"}, "design",
		shared.ThinkingTaskPlanDesign, &testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService, testutil.DiscardLogger())

	var limitError *sharederrors.ErrThinkingLimitReached
	if !errors.As(err, &limitError) || !limitError.ThoughtTooLong {
		t.Fatalf("expected thought-too-long ErrThinkingLimitReached, got %v", err)
	}
	if !strings.Contains(err.Error(), "thought too long") {
		t.Errorf("expected the message to say thought too long, got %q", err.Error())
	}
}

// T3: a model that still refuses its level after the fixed fallback gives the internal ErrThinkingLevelUnsupported.
func TestSlice27RefusedLevelAfterFallbackIsInternalUnsupported(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	core := &t1ModelCallFakeCore{answer: func(types.AgentRunRequest) (types.AgentRunResult, error) {
		return types.AgentRunResult{}, errors.New("HTTP 400: thinking level is not supported by this model")
	}}
	_, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-refuse", Model: "m"}, "intake",
		shared.ThinkingTaskForm, &testutil.RecordingEventSink{}, testutil.FixedClock(), phaseService, testutil.DiscardLogger())

	var unsupported *sharederrors.ErrThinkingLevelUnsupported
	if !errors.As(err, &unsupported) {
		t.Fatalf("expected ErrThinkingLevelUnsupported, got %v", err)
	}
	if unsupported.ExitCode() != sharederrors.ExitCodeInternalError {
		t.Errorf("expected an internal error exit code, got %d", unsupported.ExitCode())
	}
}

// T3: the planning indicator reads "Planning the design (12 s)".
func TestSlice27PlanningDesignIndicatorText(t *testing.T) {
	if got := shared.PlanningDesignText(12); got != "Planning the design (12 s)" {
		t.Errorf("PlanningDesignText(12) = %q", got)
	}
}
