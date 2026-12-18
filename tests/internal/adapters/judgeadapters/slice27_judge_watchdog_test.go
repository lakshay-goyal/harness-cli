package judgeadapters_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/judgeadapters"
	sharedservices "harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// slice27StreamingJudgeCore streams assistant_text events for longer than the time limit.
type slice27StreamingJudgeCore struct{}

func (core *slice27StreamingJudgeCore) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	for tick := 0; tick < 9; tick++ {
		select {
		case <-ctx.Done():
			return types.AgentRunResult{}, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
		data, _ := json.Marshal(types.AssistantTextData{Text: "answer text"}) //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this fake core has no *testing.T
		if err := sink.Emit(types.Event{RunID: request.RunID, Type: eventadapters.EventTypeAssistantText, Data: data}); err != nil {
			return types.AgentRunResult{}, err
		}
	}
	return codexJudgeCompletedResult(`{"score":2}`), nil
}
func (core *slice27StreamingJudgeCore) Fork(context.Context, string) (string, error) { return "", nil }

// M2: the core judge wraps its sink so streamed answer text resets the judge thinking watchdog.
func TestSlice27JudgeWatchdogResetsOnStreamedAnswerText(t *testing.T) {
	phaseService, _ := newJudgeThinkingPhaseService(t)
	sink := &testutil.RecordingEventSink{}
	inner := judgeadapters.NewCoreJudgeAdapter(&slice27StreamingJudgeCore{}, codexJudgeProfile(), sink)
	judge := sharedservices.NewThinkingFallbackJudge(inner, codexJudgeProfile().Model, sink, testutil.FixedClock(), phaseService, testutil.DiscardLogger())
	request := codexJudgeValidRequest()
	request.ThinkingLevel = "medium"
	ctx := sharedservices.WithThinkingTimeLimitOverride(context.Background(), 30*time.Millisecond)
	result, err := judge.Judge(ctx, request)
	if err != nil || string(result.VerdictJSON) != `{"score":2}` {
		t.Fatalf("expected streamed judge answer text to reset the limit, got %+v, %v", result, err)
	}
	_ = coreadapters.StopReasonCompleted
}
