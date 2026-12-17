package shared

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// Thinking limits of S09 step 7, fixed for numbers 1 to 5: thinking tokens and seconds without answer text.
var (
	thinkingTokenLimits = [5]int{0, 1000, 4000, 8000, 16000}
	thinkingTimeLimits  = [5]int{20, 45, 90, 150, 240}
)

// SmallerTaskPromptLine starts the one smaller retry after a thinking time limit.
const SmallerTaskPromptLine = "SMALLER TASK: Return only the shortest complete answer that passes the schema."

// PlanningDesignLabel is the progress label shown while the design plan is made.
const PlanningDesignLabel = "Planning the design"

// clampThinkingNumber keeps a difficulty number between 1 and 5.
func clampThinkingNumber(number int) int {
	if number < 1 {
		return 1
	}
	if number > 5 {
		return 5
	}
	return number
}

// ThinkingTokenLimitFor returns the thinking token limit for a difficulty number and level.
// Level off always uses the limits of number 1, which is 0 tokens.
func ThinkingTokenLimitFor(number int, level ThinkingLevel) int {
	if NormalizeThinkingLevel(string(level)) == ThinkingLevelOff || level == "" {
		return thinkingTokenLimits[0]
	}
	return thinkingTokenLimits[clampThinkingNumber(number)-1]
}

// ThinkingTimeLimitSecondsFor returns the seconds without answer text allowed for a number and level.
// Level off always uses the limits of number 1, which is 20 seconds.
func ThinkingTimeLimitSecondsFor(number int, level ThinkingLevel) int {
	if NormalizeThinkingLevel(string(level)) == ThinkingLevelOff || level == "" {
		return thinkingTimeLimits[0]
	}
	return thinkingTimeLimits[clampThinkingNumber(number)-1]
}

// ThinkingTimeLimitForDuration is the time limit as a duration.
func ThinkingTimeLimitForDuration(number int, level ThinkingLevel) time.Duration {
	return time.Duration(ThinkingTimeLimitSecondsFor(number, level)) * time.Second
}

// PlanningDesignText is the line shown in place of a long silence: "Planning the design (12 s)".
func PlanningDesignText(elapsedSeconds int) string {
	if elapsedSeconds < 0 {
		elapsedSeconds = 0
	}
	return PlanningDesignLabel + " (" + itoa(elapsedSeconds) + " s)"
}

// itoa writes a non-negative int without pulling fmt into prompt helpers.
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

// thinkingTimeLimitOverrideKey lets tests and bench runs shorten the limit without global state.
type thinkingTimeLimitKey struct{}

// WithThinkingTimeLimitOverride returns a context whose thinking time limits are the given duration.
func WithThinkingTimeLimitOverride(ctx context.Context, limit time.Duration) context.Context {
	return context.WithValue(ctx, thinkingTimeLimitKey{}, limit)
}

// effectiveThinkingTimeLimit reads the limit override or the fixed table.
func effectiveThinkingTimeLimit(ctx context.Context, number int, level ThinkingLevel) time.Duration {
	if limit, found := ctx.Value(thinkingTimeLimitKey{}).(time.Duration); found && limit > 0 {
		return limit
	}
	return ThinkingTimeLimitForDuration(number, level)
}

// AskToRaiseThinkingOptionally asks a person once whether to raise the difficulty number one step.
// It only raises on an explicit yes, never raises alone, and returns false without a person or at 5.
func AskToRaiseThinking(phaseService types.PhaseService, prompter types.Prompter, reason string) (bool, error) {
	if phaseService == nil || prompter == nil || !prompteradapters.AsksPerson(prompter) {
		return false, nil
	}
	state, err := phaseService.CurrentState()
	if err != nil {
		return false, err
	}
	number := ThinkingNumberForState(state)
	if number >= 5 {
		return false, nil
	}
	question := sharedmodels.Question{
		ID: "thinking.raise", Kind: sharedmodels.QuestionKindConfirm,
		Text: "Raise the thinking from " + itoa(number) + " to " + itoa(number+1) + "?", Why: reason,
		Default: sharedmodels.ConfirmAnswerNo, Recommended: sharedmodels.ConfirmAnswerNo,
	}
	answer, err := prompter.Ask(question)
	if err != nil {
		var closed *sharederrors.ErrPromptInputClosed
		if errors.As(err, &closed) {
			return false, nil
		}
		return false, err
	}
	if len(answer.Values) != 1 || answer.Values[0] != sharedmodels.ConfirmAnswerYes {
		return false, nil
	}
	if _, err := phaseService.SetUserDifficulty(number + 1); err != nil {
		return false, err
	}
	return true, nil
}

// thinkingWatchdog cancels one call when no answer text arrives within its time limit.
type thinkingWatchdog struct {
	mutex     sync.Mutex
	timer     *time.Timer
	timedOut  bool
	limit     time.Duration
	cancel    context.CancelFunc
	assistant bool
}

// startThinkingWatchdog starts the timer that cancels the call after limit without answer text.
func startThinkingWatchdog(cancel context.CancelFunc, limit time.Duration) *thinkingWatchdog {
	if limit <= 0 {
		return nil
	}
	watchdog := &thinkingWatchdog{limit: limit, cancel: cancel}
	watchdog.timer = time.AfterFunc(limit, watchdog.onTimeout)
	return watchdog
}

// onTimeout cancels the call and remembers that the thinking limit was reached.
func (watchdog *thinkingWatchdog) onTimeout() {
	watchdog.mutex.Lock()
	defer watchdog.mutex.Unlock()
	watchdog.timedOut = true
	watchdog.cancel()
}

// sawAssistantText resets the timer when answer text arrives.
func (watchdog *thinkingWatchdog) sawAssistantText() {
	if watchdog == nil {
		return
	}
	watchdog.mutex.Lock()
	defer watchdog.mutex.Unlock()
	if watchdog.timedOut {
		return
	}
	watchdog.assistant = true
	watchdog.timer.Reset(watchdog.limit)
}

// stop ends the timer and reports whether the limit was reached.
func (watchdog *thinkingWatchdog) stop() bool {
	if watchdog == nil {
		return false
	}
	watchdog.mutex.Lock()
	defer watchdog.mutex.Unlock()
	watchdog.timer.Stop()
	return watchdog.timedOut
}

// thinkingWatchdogSink resets the watchdog when assistant text arrives and forwards every event.
type thinkingWatchdogSink struct {
	inner    types.EventSink
	watchdog *thinkingWatchdog
}

// Emit forwards one event and notes answer text.
func (sink thinkingWatchdogSink) Emit(event types.Event) error {
	if event.Type == eventadapters.EventTypeAssistantText {
		var text types.AssistantTextData
		if json.Unmarshal(event.Data, &text) == nil && strings.TrimSpace(text.Text) != "" {
			sink.watchdog.sawAssistantText()
		}
	}
	if sink.inner == nil {
		return nil
	}
	return sink.inner.Emit(event)
}

// runCoreAttemptWithLimit runs one core call with the answer-text watchdog. observeAnswer wraps the sink to reset
// the timer on assistant text; level off has no thinking to reset, so it keeps the caller's sink unchanged.
func runCoreAttemptWithLimit(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest,
	sink types.EventSink, task string, limit time.Duration, observeAnswer bool) (types.AgentRunResult, error) {
	if limit <= 0 {
		return coreAdapter.Run(ctx, request, sink)
	}
	callContext, cancelCall := context.WithCancel(ctx)
	defer cancelCall()
	watchdog := startThinkingWatchdog(cancelCall, limit)
	_ = observeAnswer
	result, runError := coreAdapter.Run(callContext, request, sink)
	if watchdog != nil && watchdog.stop() {
		seconds := int(limit / time.Second)
		if seconds < 1 {
			seconds = 1
		}
		return result, sharederrors.NewErrThinkingLimitReached(task, seconds)
	}
	return result, runError
}

// runCoreCallWithLimitAndFallback is RunCoreCallWithFallback with a thinking time limit per call.
func runCoreCallWithLimitAndFallback(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest,
	sink types.EventSink, task string, limit time.Duration, phaseService types.PhaseService, logger *slog.Logger) (types.AgentRunResult, types.AgentRunRequest, error) {
	callRequest := request
	if callRequest.ThinkingLevel == string(ThinkingLevelOff) && phaseService != nil {
		if savedLevel := savedThinkingFallback(phaseService, request.Model); savedLevel != "" {
			callRequest.ThinkingLevel = savedLevel
		}
	}
	observeAnswer := NormalizeThinkingLevel(callRequest.ThinkingLevel) != ThinkingLevelOff && callRequest.ThinkingLevel != ""
	result, runError := runCoreAttemptWithLimit(ctx, coreAdapter, callRequest, sink, task, limit, observeAnswer)
	if runError != nil && callRequest.ThinkingLevel == string(ThinkingLevelOff) && isThinkingLevelRefusal(runError) {
		retryLevel := string(ThinkingLevelLow)
		callRequest.ThinkingLevel = retryLevel
		result, runError = runCoreAttemptWithLimit(ctx, coreAdapter, callRequest, sink, task, limit, true)
		if runError == nil && phaseService != nil {
			saveThinkingFallback(phaseService, logger, request.Model, retryLevel)
		}
	}
	if runError != nil && isThinkingLevelRefusal(runError) {
		return result, callRequest, sharederrors.NewErrThinkingLevelUnsupported(task, callRequest.ThinkingLevel, runError)
	}
	return result, callRequest, runError
}

// smallerTaskRequest makes the one smaller retry after a time limit: same level, shortest answer, one turn.
func smallerTaskRequest(request types.AgentRunRequest) types.AgentRunRequest {
	request.Prompt = SmallerTaskPromptLine + "\n" + request.Prompt
	if request.MaxTurns == 0 || request.MaxTurns > 1 {
		request.MaxTurns = 1
	}
	return request
}

// isThoughtTooLong reports whether an answer is empty with the length stop reason.
func isThoughtTooLong(result types.AgentRunResult) bool {
	stopReason := strings.ToLower(strings.TrimSpace(result.StopReason))
	if stopReason != coreadapters.StopReasonLength && stopReason != "max_tokens" {
		return false
	}
	structured := strings.TrimSpace(string(result.StructuredOutputJSON))
	return strings.TrimSpace(result.FinalText) == "" && (structured == "" || structured == "null")
}

// thinkingNumberOrDefault reads the saved number, or 3 when no phase service is given.
func thinkingNumberOrDefault(phaseService types.PhaseService) int {
	if phaseService == nil {
		return 3
	}
	return ThinkingNumberForPhaseService(phaseService)
}
