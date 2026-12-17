package shared

import (
	"context"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// RunHelperModel runs the core for one small helper call, such as a classification, and reports the call as one
// model_call event with the given role. The core's own events go to the same sink.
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
		Err:            runError,
	})
	return result, runError
}
