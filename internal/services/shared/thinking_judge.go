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
	level := NormalizeThinkingLevel(callRequest.ThinkingLevel)
	if level == "" {
		level = ThinkingLevelOff
	}
	if callRequest.ThinkingLevel != "" {
		callRequest.ThinkingTokenLimit = ThinkingTokenLimitFor(number, level)
	}
	task := judgeThinkingTask(request)
	result, judgeError := runJudgeAttemptWithLimit(ctx, adapter.inner, callRequest, task,
		effectiveThinkingTimeLimit(ctx, number, levelOf(callRequest.ThinkingLevel)))
	var refused *verifyerrors.ErrThinkingLevelRefused
	if judgeError != nil && callRequest.ThinkingLevel == string(ThinkingLevelOff) && errors.As(judgeError, &refused) {
		retryLevel := string(ThinkingLevelLow)
		callRequest.ThinkingLevel = retryLevel
		callRequest.ThinkingTokenLimit = ThinkingTokenLimitFor(number, ThinkingLevelLow)
		result, judgeError = runJudgeAttemptWithLimit(ctx, adapter.inner, callRequest, task,
			effectiveThinkingTimeLimit(ctx, number, ThinkingLevelLow))
		if judgeError == nil && adapter.phaseService != nil {
			saveThinkingFallback(adapter.phaseService, adapter.logger, model, retryLevel)
		}
	}
	var limitError *sharederrors.ErrThinkingLimitReached
	if errors.As(judgeError, &limitError) && !limitError.ThoughtTooLong {
		smaller := callRequest
		smaller.TaskCard = SmallerTaskPromptLine + "\n" + smaller.TaskCard
		result, judgeError = runJudgeAttemptWithLimit(ctx, adapter.inner, smaller, task,
			effectiveThinkingTimeLimit(ctx, number, levelOf(callRequest.ThinkingLevel)))
		if errors.As(judgeError, &limitError) && !limitError.ThoughtTooLong {
			judgeError = limitError
		}
	}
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
