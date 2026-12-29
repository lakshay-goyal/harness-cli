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
// exactly one model_call event with the summed usage of every paying attempt. At the time limit it cancels the call,
// tries once with a smaller task at the same level, then stops with ErrThinkingLimitReached. An empty answer with
// finish_reason length is "thought too long". When a model refuses off it retries once at low, saves that per model
// and logs it once. An answer over the answer limit is never paid for again: a plain text is split into AnswerParts
// (FinalText keeps the whole text; callers that consume plain text must prefer AnswerParts when non-empty), and
// structured JSON is returned as it is. All attempts together get request.TokenBudget: a retry may use only the tokens
// the attempts before it left. Every retry runs under its own run id (RetryRunIdentifier); the model_call event keeps
// the original request.RunID.
func RunModelCall(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest, role string,
	task string, sink types.EventSink, clock func() time.Time, phaseService types.PhaseService, logger *slog.Logger) (types.AgentRunResult, error) {
	// 1. Name the task's fixed thinking level and its token limit.
	callRequest, number := prepareModelCallRequest(request, task, phaseService)

	// 2. Make the call with the shared fallback rule and the per-level time limit.
	startedAt := clock()
	result, callRequest, runError := runCoreCallWithLimitAndFallback(ctx, coreAdapter, callRequest, sink, task, phaseService, logger)

	// 3. At the time limit, cancel the call, do not repeat it, and try once with a smaller task at the same level.
	result, callRequest, runError = retryModelCallOnTimeLimit(ctx, coreAdapter, callRequest, sink, task, number, phaseService, logger, result, runError)

	// 4. An empty answer with finish_reason length is a thinking error, never a format error.
	if runError == nil && isThoughtTooLong(result) {
		runError = sharederrors.NewErrThoughtTooLong(task)
	}

	// 5. Split a too-long plain answer. A too-long structured answer is complete and paid for, so it stays whole.
	if runError == nil && AnswerNeedsSplit(answerTextOf(result)) {
		result = splitOrKeepLongAnswer(result, role, logger)
	}

	// 6. Report the one finished call. A call that failed or was cancelled still writes its event.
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

// prepareModelCallRequest fixes the thinking level and token limit of one model call and returns its number.
func prepareModelCallRequest(request types.AgentRunRequest, task string, phaseService types.PhaseService) (types.AgentRunRequest, int) {
	callRequest := request
	if callRequest.ThinkingLevel == "" && task != "" {
		callRequest.ThinkingLevel = ThinkingLevelForRequest(phaseService, task)
	}
	level := levelOf(callRequest.ThinkingLevel)
	number := thinkingNumberOrDefault(phaseService)
	if task != "" || callRequest.ThinkingLevel != "" {
		callRequest.ThinkingTokenLimit = ThinkingTokenLimitFor(number, level)
	}
	return callRequest, number
}

// retryModelCallOnTimeLimit retries once with a smaller task at the same level after a thinking time limit. The attempt
// that reached the limit was paid for too: its usage is added to the retry's, also when the retry fails, and the retry
// gets only the tokens it left. Without tokens left there is no retry and the first attempt's error is returned.
func retryModelCallOnTimeLimit(ctx context.Context, coreAdapter types.CoreAdapter, callRequest types.AgentRunRequest,
	sink types.EventSink, task string, number int, phaseService types.PhaseService, logger *slog.Logger,
	result types.AgentRunResult, runError error) (types.AgentRunResult, types.AgentRunRequest, error) {
	var limitError *sharederrors.ErrThinkingLimitReached
	if !errors.As(runError, &limitError) || limitError.ThoughtTooLong {
		return result, callRequest, runError
	}
	firstUsage := result.Usage
	smallerRequest := smallerTaskRequest(callRequest)
	smallerRequest.TokenBudget = tokensLeft(callRequest.TokenBudget, firstUsage)
	if callRequest.TokenBudget > 0 && smallerRequest.TokenBudget == 0 {
		return result, callRequest, runError
	}
	smallerRequest.ThinkingTokenLimit = ThinkingTokenLimitFor(number, levelOf(callRequest.ThinkingLevel))
	result, callRequest, runError = runCoreCallWithLimitAndFallback(ctx, coreAdapter, smallerRequest, sink, task, phaseService, logger)
	result.Usage = addRunUsage(firstUsage, result.Usage)
	if errors.As(runError, &limitError) && !limitError.ThoughtTooLong {
		runError = limitError
	}
	return result, callRequest, runError
}

// tokensLeft returns what an attempt with this usage left of a token budget, never below 0. No budget (0) stays 0.
func tokensLeft(tokenBudget int, usage types.Usage) int {
	return max(0, tokenBudget-usage.InputTokens-usage.OutputTokens)
}

// answerTextOf returns the answer Forge checks for size: structured JSON when present, else final text.
func answerTextOf(result types.AgentRunResult) string {
	structured := strings.TrimSpace(string(result.StructuredOutputJSON))
	if structured != "" && structured != "null" {
		return string(result.StructuredOutputJSON)
	}
	return result.FinalText
}

// hasStructuredAnswer reports whether the result holds structured JSON rather than plain text.
func hasStructuredAnswer(result types.AgentRunResult) bool {
	structured := strings.TrimSpace(string(result.StructuredOutputJSON))
	return structured != "" && structured != "null"
}

// splitOrKeepLongAnswer handles an answer over the answer limit. A structured answer is kept whole, because each caller
// checks its own real limits, and only its length is logged. A plain answer fills AnswerParts with its parts, and
// FinalText keeps the whole text.
func splitOrKeepLongAnswer(result types.AgentRunResult, role string, logger *slog.Logger) types.AgentRunResult {
	answerText := answerTextOf(result)
	if hasStructuredAnswer(result) {
		if logger != nil {
			logger.Info("long structured model answer kept whole", "role", role, "tokens", EstimatePromptTokens(answerText))
		}
		return result
	}
	result.AnswerParts = SplitAnswer(answerText)
	if logger != nil {
		logger.Warn("plain model answer is over about 1500 tokens; split into parts", "role", role,
			"parts", len(result.AnswerParts), "tokens", EstimatePromptTokens(answerText))
	}
	return result
}

// addRunUsage sums the tokens and cost of two paying calls of one task for the result and its one model_call event.
func addRunUsage(first types.Usage, second types.Usage) types.Usage {
	combined := first
	if combined.Model == "" {
		combined.Model = second.Model
	}
	combined.InputTokens += second.InputTokens
	combined.OutputTokens += second.OutputTokens
	combined.ThinkingTokens += second.ThinkingTokens
	combined.CacheReadTokens += second.CacheReadTokens
	combined.CacheWriteTokens += second.CacheWriteTokens
	combined.CostUSD += second.CostUSD
	combined.UnknownCostTokens = UnknownCostTokensOf(first) + UnknownCostTokensOf(second)
	combined.OverBudgetTokens += second.OverBudgetTokens
	combined.ThinkingTokensKnown = first.ThinkingTokensKnown && second.ThinkingTokensKnown
	combined.ThinkingMS += second.ThinkingMS
	combined.ThinkingMSKnown = first.ThinkingMSKnown && second.ThinkingMSKnown
	combined.CostSource = combinedCostSource(first, second)
	combined.UnknownCostTokensKnown = combined.CostSource == types.CostSourceUnknown
	return combined
}

// combinedCostSource keeps the weakest cost source of a sum: unknown beats an estimate, and an estimate beats a cost.
func combinedCostSource(first types.Usage, second types.Usage) string {
	if first.CostSource == types.CostSourceUnknown || second.CostSource == types.CostSourceUnknown {
		return types.CostSourceUnknown
	}
	if first.CostSource == types.CostSourceOpenRouterListPrice || second.CostSource == types.CostSourceOpenRouterListPrice {
		return types.CostSourceOpenRouterListPrice
	}
	if first.CostSource == types.CostSourceClaudeListPrice || second.CostSource == types.CostSourceClaudeListPrice {
		return types.CostSourceClaudeListPrice
	}
	if first.CostSource != "" {
		return first.CostSource
	}
	return second.CostSource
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
