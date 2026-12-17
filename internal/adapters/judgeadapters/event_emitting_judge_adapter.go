package judgeadapters

import (
	"context"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// eventEmittingJudgeAdapter wraps any judge and reports every call as one model_call event.
type eventEmittingJudgeAdapter struct {
	inner    types.JudgeAdapter
	provider string
	sink     types.EventSink
	clock    func() time.Time
}

// NewEventEmittingJudgeAdapter returns a judge that answers like inner and sends one model_call event per call.
// provider is one of the ModelProvider constants.
func NewEventEmittingJudgeAdapter(inner types.JudgeAdapter, provider string, sink types.EventSink, clock func() time.Time) types.JudgeAdapter {
	return &eventEmittingJudgeAdapter{inner: inner, provider: provider, sink: sink, clock: clock}
}

// Judge asks the inner judge, reports the call and returns the inner answer unchanged.
func (adapter *eventEmittingJudgeAdapter) Judge(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	startedAt := adapter.clock()
	result, judgeError := adapter.inner.Judge(ctx, request)
	eventadapters.EmitModelCall(adapter.sink, request.RunID, eventadapters.ModelCall{
		Role:           request.Role,
		Provider:       adapter.provider,
		RequestedModel: request.Model,
		Usage:          result.Usage,
		Duration:       adapter.clock().Sub(startedAt),
		Err:            judgeError,
		ThinkingLevel:  request.ThinkingLevel,
	})
	return result, judgeError
}
