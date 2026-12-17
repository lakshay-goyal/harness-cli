package shared

import (
	"context"
	"errors"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// errHelperCallStopped marks a helper call that ended before its answer was complete, for example at its turn limit.
var errHelperCallStopped = errors.New("the helper call stopped before it was complete")

// RunHelperModel runs the core for one helper call, such as a classification or the interview, and reports the call as
// one model_call event with the given role. The core's own events go to the same sink. Both describe the same call: the
// cost is counted from the core's run_finished event only.
func RunHelperModel(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest, role string,
	sink types.EventSink, clock func() time.Time) (types.AgentRunResult, error) {
	startedAt := clock()
	result, runError := coreAdapter.Run(ctx, request, sink)
	eventadapters.EmitModelCall(sink, request.RunID, eventadapters.ModelCall{
		Role:           role,
		Provider:       eventadapters.ModelProviderCore,
		RequestedModel: request.Model,
		Usage:          result.Usage,
		Duration:       clock().Sub(startedAt),
		Err:            helperCallProblem(result, runError),
	})
	return result, runError
}

// helperCallProblem returns why a helper call did not work, or nil when it did.
func helperCallProblem(result types.AgentRunResult, runError error) error {
	if runError != nil {
		return runError
	}
	if result.StopReason != coreadapters.StopReasonCompleted {
		return errHelperCallStopped
	}
	return nil
}
