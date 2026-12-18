package shared

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// errHelperCallStopped marks a helper call that ended before its answer was complete, for example at its turn limit.
var errHelperCallStopped = errors.New("the helper call stopped before it was complete")

// RunHelperModel keeps the old helper call entry point: one core call with its one model_call event.
func RunHelperModel(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest, role string,
	sink types.EventSink, clock func() time.Time) (types.AgentRunResult, error) {
	return RunModelCall(ctx, coreAdapter, request, role, "", sink, clock, nil, nil)
}

// RunModelCall runs one core model call for a named task, sends its fixed thinking level and limits, and emits
// exactly one model_call event. At the time limit it cancels the call, tries once with a smaller task at the same
// level, then stops with ErrThinkingLimitReached. An empty answer with finish_reason length is "thought too long".
// When a model refuses off it retries once at low, saves that per model and logs it once.
func RunModelCall(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest, role string,
	task string, sink types.EventSink, clock func() time.Time, phaseService types.PhaseService, logger *slog.Logger) (types.AgentRunResult, error) {
	// 1. Name the task's fixed thinking level and its token limit.
	callRequest := request
	if callRequest.ThinkingLevel == "" && task != "" {
		callRequest.ThinkingLevel = ThinkingLevelForRequest(phaseService, task)
	}
	level := NormalizeThinkingLevel(callRequest.ThinkingLevel)
	if level == "" {
		level = ThinkingLevelOff
	}
	number := thinkingNumberOrDefault(phaseService)
	if task != "" || callRequest.ThinkingLevel != "" {
		callRequest.ThinkingTokenLimit = ThinkingTokenLimitFor(number, level)
	}

	// 2. Make the call with the shared fallback rule and the per-level time limit.
	startedAt := clock()
	result, callRequest, runError := runCoreCallWithLimitAndFallback(ctx, coreAdapter, callRequest, sink, task, phaseService, logger)

	// 3. At the time limit, cancel the call, do not repeat it, and try once with a smaller task at the same level.
	var limitError *sharederrors.ErrThinkingLimitReached
	if errors.As(runError, &limitError) && !limitError.ThoughtTooLong {
		smallerRequest := smallerTaskRequest(callRequest)
		smallerRequest.ThinkingTokenLimit = ThinkingTokenLimitFor(number, levelOf(callRequest.ThinkingLevel))
		result, callRequest, runError = runCoreCallWithLimitAndFallback(ctx, coreAdapter, smallerRequest, sink, task, phaseService, logger)
		if errors.As(runError, &limitError) && !limitError.ThoughtTooLong {
			runError = limitError
		}
	}

	// 4. An empty answer with finish_reason length is a thinking error, never a format error.
	if runError == nil && isThoughtTooLong(result) {
		runError = sharederrors.NewErrThoughtTooLong(task)
	}

	answerText := string(result.StructuredOutputJSON)
	if strings.TrimSpace(answerText) == "" {
		answerText = result.FinalText
	}
	if AnswerNeedsSplit(answerText) && logger != nil {
		logger.Warn("model answer is over about 1500 tokens; split larger tasks", "role", role, "parts", len(SplitAnswer(answerText)))
	}

	// 5. Report the one finished call. A call that failed or was cancelled still writes its event.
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
	return runCoreCallWithLimitAndFallback(ctx, coreAdapter, request, sink, "", phaseService, logger)
}

// savedThinkingFallback reads the model's saved lowest accepted level from state.json, or "".
func savedThinkingFallback(phaseService types.PhaseService, model string) string {
	state, err := phaseService.CurrentState()
	if err != nil || state == nil {
		return ""
	}
	return strings.TrimSpace(state.ThinkingFallbacks[model])
}

// saveThinkingFallback saves the model's fallback in one checked change and logs it once, when it changed.
func saveThinkingFallback(phaseService types.PhaseService, logger *slog.Logger, model string, level string) {
	changed, err := phaseService.RecordThinkingFallback(model, level)
	if err != nil {
		if logger != nil {
			logger.Warn("saving the thinking fallback failed", "model", model, "error", err)
		}
		return
	}
	if changed && logger != nil {
		logger.Info("thinking level fallback saved", "model", model, "level", level)
	}
}

// isThinkingLevelRefusal reports whether a model error is a refusal of the thinking option rather than a network failure.
func isThinkingLevelRefusal(err error) bool {
	return openrouteradapters.IsThinkingLevelRefusal(err)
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
