package shared

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/types"
)

// thinkingFallbackJudge is the service-layer judge wrapper: it applies the saved per-model fallback, retries an
// off refusal once at low, saves and logs the fallback once, and reports one model_call event.
type thinkingFallbackJudge struct {
	inner        types.JudgeAdapter
	defaultModel string
	sink         types.EventSink
	clock        func() time.Time
	phaseService types.PhaseService
	logger       *slog.Logger
}

// NewThinkingFallbackJudge wraps a core judge adapter with the thinking fallback rules and its one model_call event.
func NewThinkingFallbackJudge(inner types.JudgeAdapter, defaultModel string, sink types.EventSink, clock func() time.Time,
	phaseService types.PhaseService, logger *slog.Logger) types.JudgeAdapter {
	if clock == nil {
		clock = time.Now
	}
	return &thinkingFallbackJudge{inner: inner, defaultModel: defaultModel, sink: sink,
		clock: clock, phaseService: phaseService, logger: logger}
}

// Judge runs the inner judge with the model's effective thinking level, limits, one smaller retry after a time
// limit, the off->low fallback and one model_call event.
func (adapter *thinkingFallbackJudge) Judge(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	startedAt := adapter.clock()
	callRequest, model, number := adapter.prepareJudgeRequest(request)
	task := judgeThinkingTask(request)
	result, judgeError := runJudgeAttemptWithLimit(ctx, adapter.inner, callRequest, task,
		effectiveThinkingTimeLimit(ctx, number, levelOf(callRequest.ThinkingLevel)))
	callRequest, result, judgeError = adapter.retryRefusedOff(ctx, callRequest, model, task, number, result, judgeError)
	result, judgeError = retrySmallerJudgeTask(ctx, adapter.inner, callRequest, task, number, result, judgeError)
	if judgeError != nil && isThinkingLevelRefusal(judgeError) {
		judgeError = sharederrors.NewErrThinkingLevelUnsupported(task, callRequest.ThinkingLevel, judgeError)
	}
	eventadapters.EmitModelCall(adapter.sink, request.RunID, eventadapters.ModelCall{
		Role: request.Role, Provider: eventadapters.ModelProviderCore, RequestedModel: request.Model,
		Usage: result.Usage, Duration: adapter.clock().Sub(startedAt), Err: judgeError,
		ThinkingLevel: callRequest.ThinkingLevel,
	})
	return result, judgeError
}

// prepareJudgeRequest applies the default model, saved thinking fallback and token limit to the request.
func (adapter *thinkingFallbackJudge) prepareJudgeRequest(request types.JudgeRequest) (types.JudgeRequest, string, int) {
	callRequest := request
	model := request.Model
	if model == "" {
		model = adapter.defaultModel
	}
	number := thinkingNumberOrDefault(adapter.phaseService)
	if callRequest.ThinkingLevel == string(ThinkingLevelOff) && adapter.phaseService != nil {
		if savedLevel := savedThinkingFallback(adapter.phaseService, model); savedLevel != "" {
			callRequest.ThinkingLevel = savedLevel
		}
	}
	level := levelOf(callRequest.ThinkingLevel)
	if callRequest.ThinkingLevel != "" {
		callRequest.ThinkingTokenLimit = ThinkingTokenLimitFor(number, level)
	}
	return callRequest, model, number
}

// retryRefusedOff retries a refused off-level judge call once at low, under its own run id, and saves the fallback.
func (adapter *thinkingFallbackJudge) retryRefusedOff(ctx context.Context, callRequest types.JudgeRequest, model string,
	task string, number int, result types.JudgeResult, judgeError error) (types.JudgeRequest, types.JudgeResult, error) {
	var refused *verifyerrors.ErrThinkingLevelRefused
	if judgeError == nil || callRequest.ThinkingLevel != string(ThinkingLevelOff) || !errors.As(judgeError, &refused) {
		return callRequest, result, judgeError
	}
	retryLevel := string(ThinkingLevelLow)
	callRequest.EventRunID = FirstEventRunIdentifier(callRequest.EventRunID, callRequest.RunID)
	callRequest.RunID = RetryRunIdentifier(callRequest.RunID, lowLevelRetryRunSuffix)
	callRequest.ThinkingLevel = retryLevel
	callRequest.ThinkingTokenLimit = ThinkingTokenLimitFor(number, ThinkingLevelLow)
	result, judgeError = runJudgeAttemptWithLimit(ctx, adapter.inner, callRequest, task,
		effectiveThinkingTimeLimit(ctx, number, ThinkingLevelLow))
	if judgeError == nil && adapter.phaseService != nil {
		saveThinkingFallback(adapter.phaseService, adapter.logger, model, retryLevel)
	}
	return callRequest, result, judgeError
}

// retrySmallerJudgeTask retries a judge call once with a smaller task, under its own run id, after a thinking time limit.
// The attempt that reached the limit was paid for too, so its usage is added to the retry's, also when the retry fails.
func retrySmallerJudgeTask(ctx context.Context, inner types.JudgeAdapter, callRequest types.JudgeRequest, task string,
	number int, result types.JudgeResult, judgeError error) (types.JudgeResult, error) {
	var limitError *sharederrors.ErrThinkingLimitReached
	if !errors.As(judgeError, &limitError) || limitError.ThoughtTooLong {
		return result, judgeError
	}
	firstUsage := result.Usage
	smaller := callRequest
	smaller.EventRunID = FirstEventRunIdentifier(callRequest.EventRunID, callRequest.RunID)
	smaller.RunID = RetryRunIdentifier(callRequest.RunID, smallerTaskRetryRunSuffix)
	smaller.TaskCard = SmallerTaskPromptLine + "\n" + smaller.TaskCard
	result, judgeError = runJudgeAttemptWithLimit(ctx, inner, smaller, task,
		effectiveThinkingTimeLimit(ctx, number, levelOf(callRequest.ThinkingLevel)))
	result.Usage = addRunUsage(firstUsage, result.Usage)
	if errors.As(judgeError, &limitError) && !limitError.ThoughtTooLong {
		judgeError = limitError
	}
	return result, judgeError
}

// judgeThinkingTask names the task of a judge call in a thinking error.
func judgeThinkingTask(request types.JudgeRequest) string {
	if strings.TrimSpace(request.Role) != "" {
		return request.Role
	}
	return "judge"
}

// runJudgeAttemptWithLimit runs one judge attempt cancelled after limit without an answer.
func runJudgeAttemptWithLimit(ctx context.Context, inner types.JudgeAdapter, request types.JudgeRequest, task string, limit time.Duration) (types.JudgeResult, error) {
	if limit <= 0 {
		return inner.Judge(ctx, request)
	}
	callContext, cancelCall := context.WithCancel(ctx)
	defer cancelCall()
	watchdog := startThinkingWatchdog(cancelCall, limit)
	if watchdog != nil {
		callContext = WithAssistantTextObserver(callContext, watchdog.sawAssistantText)
	}
	progress := startThinkingProgress(callContext)
	defer progress.stop()
	result, err := inner.Judge(callContext, request)
	if watchdog != nil && watchdog.stop() {
		seconds := int(limit / time.Second)
		if seconds < 1 {
			seconds = 1
		}
		return result, sharederrors.NewErrThinkingLimitReached(task, seconds)
	}
	return result, err
}
