package shared

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"harness_cli/internal/adapters/eventadapters"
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

// Judge runs the inner judge with the model's effective thinking level and reports one model_call event.
func (adapter *thinkingFallbackJudge) Judge(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	startedAt := adapter.clock()
	callRequest := request
	model := request.Model
	if model == "" {
		model = adapter.defaultModel
	}
	if callRequest.ThinkingLevel == string(ThinkingLevelOff) && adapter.phaseService != nil {
		if savedLevel := savedThinkingFallback(adapter.phaseService, model); savedLevel != "" {
			callRequest.ThinkingLevel = savedLevel
		}
	}
	result, judgeError := adapter.inner.Judge(ctx, callRequest)
	var refused *verifyerrors.ErrThinkingLevelRefused
	if judgeError != nil && callRequest.ThinkingLevel == string(ThinkingLevelOff) && errors.As(judgeError, &refused) {
		retryLevel := string(ThinkingLevelLow)
		callRequest.ThinkingLevel = retryLevel
		result, judgeError = adapter.inner.Judge(ctx, callRequest)
		if judgeError == nil && adapter.phaseService != nil {
			saveThinkingFallback(adapter.phaseService, adapter.logger, model, retryLevel)
		}
	}
	eventadapters.EmitModelCall(adapter.sink, request.RunID, eventadapters.ModelCall{
		Role: request.Role, Provider: eventadapters.ModelProviderCore, RequestedModel: request.Model,
		Usage: result.Usage, Duration: adapter.clock().Sub(startedAt), Err: judgeError,
		ThinkingLevel: callRequest.ThinkingLevel,
	})
	return result, judgeError
}
