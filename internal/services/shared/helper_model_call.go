package shared

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// errHelperCallStopped marks a helper call that ended before its answer was complete, for example at its turn limit.
var errHelperCallStopped = errors.New("the helper call stopped before it was complete")

// RunHelperModel keeps the old helper call entry point: one core call with its one model_call event.
func RunHelperModel(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest, role string,
	sink types.EventSink, clock func() time.Time) (types.AgentRunResult, error) {
	return RunModelCall(ctx, coreAdapter, request, role, "", sink, clock, nil, nil)
}

// RunModelCall runs one core model call for a named task, sends its fixed thinking level and emits exactly one
// model_call event. When a model refuses off it retries once at low, saves that per model and logs it once.
func RunModelCall(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest, role string,
	task string, sink types.EventSink, clock func() time.Time, phaseService types.PhaseService, logger *slog.Logger) (types.AgentRunResult, error) {
	// 1. Name the task's fixed thinking level.
	callRequest := request
	if callRequest.ThinkingLevel == "" && task != "" {
		callRequest.ThinkingLevel = ThinkingLevelForRequest(phaseService, task)
	}

	// 2. Make the call with the shared fallback rule for a model that refused off before.
	startedAt := clock()
	result, callRequest, runError := RunCoreCallWithFallback(ctx, coreAdapter, callRequest, sink, phaseService, logger)

	// 3. Report the one finished call. A call that failed or was cancelled still writes its event.
	eventadapters.EmitModelCall(sink, request.RunID, eventadapters.ModelCall{
		Role:           role,
		Provider:       eventadapters.ModelProviderCore,
		RequestedModel: request.Model,
		Usage:          result.Usage,
		Duration:       clock().Sub(startedAt),
		Err:            helperCallProblem(result, runError),
		ThinkingLevel:  callRequest.ThinkingLevel,
	})
	return result, runError
}

// RunCoreCallWithFallback runs one core call at request.ThinkingLevel: off uses the model's saved fallback and,
// when the model refuses off, retries once at low, saves that fallback and logs it once. It returns the result,
// the request as sent and the call error.
func RunCoreCallWithFallback(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest,
	sink types.EventSink, phaseService types.PhaseService, logger *slog.Logger) (types.AgentRunResult, types.AgentRunRequest, error) {
	callRequest := request
	if callRequest.ThinkingLevel == string(ThinkingLevelOff) && phaseService != nil {
		if savedLevel := savedThinkingFallback(phaseService, request.Model); savedLevel != "" {
			callRequest.ThinkingLevel = savedLevel
		}
	}
	result, runError := coreAdapter.Run(ctx, callRequest, sink)
	if runError != nil && callRequest.ThinkingLevel == string(ThinkingLevelOff) && isThinkingLevelRefusal(runError) {
		retryLevel := string(ThinkingLevelLow)
		callRequest.ThinkingLevel = retryLevel
		result, runError = coreAdapter.Run(ctx, callRequest, sink)
		if runError == nil && phaseService != nil {
			saveThinkingFallback(phaseService, logger, request.Model, retryLevel)
		}
	}
	return result, callRequest, runError
}

// savedThinkingFallback reads the model's saved lowest accepted level from state.json, or "".
func savedThinkingFallback(phaseService types.PhaseService, model string) string {
	state, err := phaseService.CurrentState()
	if err != nil || state == nil {
		return ""
	}
	return strings.TrimSpace(state.ThinkingFallbacks[model])
}

// saveThinkingFallback saves the model's fallback under the state lock and logs it once, when it is new.
func saveThinkingFallback(phaseService types.PhaseService, logger *slog.Logger, model string, level string) {
	alreadySaved := savedThinkingFallback(phaseService, model) == level
	if err := phaseService.SetThinkingFallback(model, level); err != nil {
		if logger != nil {
			logger.Warn("saving the thinking fallback failed", "model", model, "error", err)
		}
		return
	}
	if !alreadySaved && logger != nil {
		logger.Info("thinking level fallback saved", "model", model, "level", level)
	}
}

// isThinkingLevelRefusal reports whether a model error is a refusal of the thinking option rather than a network failure.
func isThinkingLevelRefusal(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	for _, word := range []string{"thinking", "reasoning", "effort"} {
		if !strings.Contains(lower, word) {
			continue
		}
		for _, marker := range []string{"not support", "unsupported", "invalid", "refus", "400", "none", "disabled", "off"} {
			if strings.Contains(lower, marker) {
				return true
			}
		}
	}
	return false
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
