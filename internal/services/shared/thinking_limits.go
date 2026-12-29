package shared

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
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

// minimumStructuredOutputLimit is the least time a call that answers through an output schema may take without
// streamed text: the whole answer is written before any of it arrives.
const minimumStructuredOutputLimit = 180 * time.Second

// SmallerTaskPromptLine starts the one smaller retry after a thinking time limit.
const SmallerTaskPromptLine = "SMALLER TASK: Return only the shortest complete answer that passes the schema."

// PlanningDesignLabel is the progress label shown while the design plan is made.
const PlanningDesignLabel = "Planning the design"

// Every retry of a model call is a new run on the sidecar host, so it gets its own run id: the original id plus a
// suffix that names the retry. After a time limit Forge stops waiting while the host is still winding the first run
// down, and the host refuses a run id that is still running.
const (
	smallerTaskRetryRunSuffix = "-retry-smaller"
	lowLevelRetryRunSuffix    = "-retry-low"
	// maxRunIdentifierLength is the longest run id the core accepts (^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$).
	maxRunIdentifierLength = 100
)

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

// thinkingTimeLimitByLevelKey lets tests give a different short limit per level without global state.
type thinkingTimeLimitByLevelKey struct{}

// WithThinkingTimeLimitOverrideForLevel returns a context with a short time limit for one level.
func WithThinkingTimeLimitOverrideForLevel(ctx context.Context, level ThinkingLevel, limit time.Duration) context.Context {
	existing, _ := ctx.Value(thinkingTimeLimitByLevelKey{}).(map[ThinkingLevel]time.Duration)
	next := map[ThinkingLevel]time.Duration{}
	for key, value := range existing {
		next[key] = value
	}
	next[level] = limit
	return context.WithValue(ctx, thinkingTimeLimitByLevelKey{}, next)
}

// hasTimeLimitOverride reports whether the context carries a test or bench limit. Such a limit is used as it is, also
// for a call with an output schema.
func hasTimeLimitOverride(ctx context.Context) bool {
	return ctx.Value(thinkingTimeLimitKey{}) != nil || ctx.Value(thinkingTimeLimitByLevelKey{}) != nil
}

// effectiveThinkingTimeLimit reads the per-level or single limit override, or the fixed table.
func effectiveThinkingTimeLimit(ctx context.Context, number int, level ThinkingLevel) time.Duration {
	if limits, found := ctx.Value(thinkingTimeLimitByLevelKey{}).(map[ThinkingLevel]time.Duration); found {
		if limit := limits[level]; limit > 0 {
			return limit
		}
	}
	if limit, found := ctx.Value(thinkingTimeLimitKey{}).(time.Duration); found && limit > 0 {
		return limit
	}
	return ThinkingTimeLimitForDuration(number, level)
}

// thinkingProgressConfig is the progress callback for a long model wait.
type thinkingProgressConfig struct {
	clock  func() time.Time
	report func(elapsed time.Duration)
}

type thinkingProgressKey struct{}
type thinkingProgressIntervalKey struct{}

// WithThinkingProgress returns a context whose calls report elapsed waiting time through report.
func WithThinkingProgress(ctx context.Context, clock func() time.Time, report func(elapsed time.Duration)) context.Context {
	if clock == nil {
		clock = time.Now
	}
	return context.WithValue(ctx, thinkingProgressKey{}, thinkingProgressConfig{clock: clock, report: report})
}

// WithThinkingProgressInterval returns a context whose thinking progress tick uses the given interval.
func WithThinkingProgressInterval(ctx context.Context, interval time.Duration) context.Context {
	return context.WithValue(ctx, thinkingProgressIntervalKey{}, interval)
}

// thinkingProgressInterval reads the progress tick interval, one second by default.
func thinkingProgressInterval(ctx context.Context) time.Duration {
	if interval, found := ctx.Value(thinkingProgressIntervalKey{}).(time.Duration); found && interval > 0 {
		return interval
	}
	return time.Second
}

// thinkingProgressTimer reports elapsed waiting time until stopped.
type thinkingProgressTimer struct {
	mutex    sync.Mutex
	stopped  bool
	timer    *time.Timer
	interval time.Duration
	started  time.Time
	config   thinkingProgressConfig
}

// startThinkingProgress starts a timer that reports elapsed time every interval.
func startThinkingProgress(ctx context.Context) *thinkingProgressTimer {
	config, found := ctx.Value(thinkingProgressKey{}).(thinkingProgressConfig)
	if !found || config.report == nil {
		return nil
	}
	progress := &thinkingProgressTimer{interval: thinkingProgressInterval(ctx), started: config.clock(), config: config}
	progress.mutex.Lock()
	progress.timer = time.AfterFunc(progress.interval, progress.tick)
	progress.mutex.Unlock()
	return progress
}

// tick reports the elapsed time and schedules the next tick, unless stopped.
func (progress *thinkingProgressTimer) tick() {
	progress.mutex.Lock()
	if progress.stopped {
		progress.mutex.Unlock()
		return
	}
	elapsed := progress.config.clock().Sub(progress.started)
	progress.timer = time.AfterFunc(progress.interval, progress.tick)
	progress.mutex.Unlock()
	progress.config.report(elapsed)
}

// stop ends the progress timer.
func (progress *thinkingProgressTimer) stop() {
	if progress == nil {
		return
	}
	progress.mutex.Lock()
	defer progress.mutex.Unlock()
	progress.stopped = true
	if progress.timer != nil {
		progress.timer.Stop()
	}
}

// AskToRaiseThinking asks a person once whether to raise the difficulty number one step.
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
	raised, err := askRaiseThinking(prompter, number, reason)
	if !raised || err != nil {
		return false, err
	}
	if _, err := phaseService.SetUserDifficulty(number + 1); err != nil {
		return false, err
	}
	return true, nil
}

// askRaiseThinking asks the one confirm question and reports whether the person said yes.
func askRaiseThinking(prompter types.Prompter, number int, reason string) (bool, error) {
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
	return len(answer.Values) == 1 && answer.Values[0] == sharedmodels.ConfirmAnswerYes, nil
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

// assistantTextObserverKey carries the callback that resets a judge watchdog when answer text arrives.
type assistantTextObserverKey struct{}

// WithAssistantTextObserver returns a context that calls observer when answer text arrives.
func WithAssistantTextObserver(ctx context.Context, observer func()) context.Context {
	return context.WithValue(ctx, assistantTextObserverKey{}, observer)
}

// NotifyAssistantText calls the answer-text observer of ctx, when present.
func NotifyAssistantText(ctx context.Context) {
	if observer, ok := ctx.Value(assistantTextObserverKey{}).(func()); ok && observer != nil {
		observer()
	}
}

// assistantTextObserverSink notifies the context observer on assistant text and forwards every event.
type assistantTextObserverSink struct {
	notify func()
	inner  types.EventSink
}

// Emit forwards one event and notifies answer text.
func (sink assistantTextObserverSink) Emit(event types.Event) error {
	if event.Type == eventadapters.EventTypeAssistantText {
		var text types.AssistantTextData
		if json.Unmarshal(event.Data, &text) == nil && strings.TrimSpace(text.Text) != "" {
			sink.notify()
		}
	}
	if sink.inner == nil {
		return nil
	}
	return sink.inner.Emit(event)
}

// WrapSinkForAssistantText wraps a sink so assistant_text events notify the context observer.
func WrapSinkForAssistantText(ctx context.Context, sink types.EventSink) types.EventSink {
	if ctx == nil {
		return sink
	}
	observer, ok := ctx.Value(assistantTextObserverKey{}).(func())
	if !ok {
		return sink
	}
	return assistantTextObserverSink{notify: func() { observer() }, inner: sink}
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

// runCoreAttemptWithLimit runs one core call with the answer-text watchdog. The sink is wrapped so streamed answer
// text resets the watchdog timer for every thinking level, including off.
func runCoreAttemptWithLimit(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest,
	sink types.EventSink, task string, limit time.Duration) (types.AgentRunResult, error) {
	if limit <= 0 {
		return coreAdapter.Run(ctx, request, sink)
	}
	if !hasTimeLimitOverride(ctx) {
		limit = StructuredOutputTimeLimit(request, limit)
	}
	callContext, cancelCall := context.WithCancel(ctx)
	defer cancelCall()
	watchdog := startThinkingWatchdog(cancelCall, limit)
	progress := startThinkingProgress(callContext)
	defer progress.stop()
	attemptSink := sink
	if watchdog != nil {
		attemptSink = thinkingWatchdogSink{inner: sink, watchdog: watchdog}
	}
	result, runError := coreAdapter.Run(callContext, request, attemptSink)
	if watchdog != nil && watchdog.stop() {
		seconds := int(limit / time.Second)
		if seconds < 1 {
			seconds = 1
		}
		return result, sharederrors.NewErrThinkingLimitReached(task, seconds)
	}
	return result, runError
}

// StructuredOutputTimeLimit gives a call that answers through an output schema at least
// minimumStructuredOutputLimit. Such an answer (a design spec, a research answer) arrives whole at the end, not as
// streamed text, so the time the model spends writing it would otherwise count as silence and cut off a model that
// is working. A call without an output schema keeps its limit.
func StructuredOutputTimeLimit(request types.AgentRunRequest, limit time.Duration) time.Duration {
	if len(request.OutputSchemaJSON) == 0 || limit >= minimumStructuredOutputLimit {
		return limit
	}
	return minimumStructuredOutputLimit
}

// timeLimitForLevel returns the thinking time limit for a task, number and level.
func timeLimitForLevel(ctx context.Context, task string, number int, level ThinkingLevel) time.Duration {
	if task == "" {
		return 0
	}
	return effectiveThinkingTimeLimit(ctx, number, level)
}

// levelOf reads a request level, with blank as off.
func levelOf(level string) ThinkingLevel {
	normalized := NormalizeThinkingLevel(level)
	if normalized == "" {
		return ThinkingLevelOff
	}
	return normalized
}

// runCoreCallWithLimitAndFallback is RunCoreCallWithFallback with the thinking time limit recomputed whenever
// the level changes (saved fallback or off refusal retry to low).
func runCoreCallWithLimitAndFallback(ctx context.Context, coreAdapter types.CoreAdapter, request types.AgentRunRequest,
	sink types.EventSink, task string, phaseService types.PhaseService, logger *slog.Logger) (types.AgentRunResult, types.AgentRunRequest, error) {
	callRequest := request
	number := thinkingNumberOrDefault(phaseService)
	if callRequest.ThinkingLevel == string(ThinkingLevelOff) && phaseService != nil {
		if savedLevel := savedThinkingFallback(phaseService, request.Model); savedLevel != "" {
			callRequest.ThinkingLevel = savedLevel
		}
	}
	if callRequest.ThinkingLevel != "" {
		callRequest.ThinkingTokenLimit = ThinkingTokenLimitFor(number, levelOf(callRequest.ThinkingLevel))
	}
	result, runError := runCoreAttemptWithLimit(ctx, coreAdapter, callRequest, sink, task,
		timeLimitForLevel(ctx, task, number, levelOf(callRequest.ThinkingLevel)))
	callRequest, result, runError = retryCoreCallAtLow(ctx, coreAdapter, callRequest, request.Model, sink, task,
		number, phaseService, logger, result, runError)
	if runError != nil && isThinkingLevelRefusal(runError) {
		return result, callRequest, sharederrors.NewErrThinkingLevelUnsupported(task, callRequest.ThinkingLevel, runError)
	}
	return result, callRequest, runError
}

// retryCoreCallAtLow retries a refused off-level core call once at low, under its own run id, and saves the fallback.
func retryCoreCallAtLow(ctx context.Context, coreAdapter types.CoreAdapter, callRequest types.AgentRunRequest,
	model string, sink types.EventSink, task string, number int, phaseService types.PhaseService, logger *slog.Logger,
	result types.AgentRunResult, runError error) (types.AgentRunRequest, types.AgentRunResult, error) {
	if runError == nil || callRequest.ThinkingLevel != string(ThinkingLevelOff) || !isThinkingLevelRefusal(runError) {
		return callRequest, result, runError
	}
	retryLevel := string(ThinkingLevelLow)
	callRequest.EventRunID = FirstEventRunIdentifier(callRequest.EventRunID, callRequest.RunID)
	callRequest.RunID = RetryRunIdentifier(callRequest.RunID, lowLevelRetryRunSuffix)
	callRequest.ThinkingLevel = retryLevel
	callRequest.ThinkingTokenLimit = ThinkingTokenLimitFor(number, ThinkingLevelLow)
	result, runError = runCoreAttemptWithLimit(ctx, coreAdapter, callRequest, sink, task,
		timeLimitForLevel(ctx, task, number, ThinkingLevelLow))
	if runError == nil && phaseService != nil {
		saveThinkingFallback(phaseService, logger, model, retryLevel)
	}
	return callRequest, result, runError
}

// smallerTaskRequest makes the one smaller retry after a time limit: same level, shortest answer, one turn, own run id.
func smallerTaskRequest(request types.AgentRunRequest) types.AgentRunRequest {
	request.EventRunID = FirstEventRunIdentifier(request.EventRunID, request.RunID)
	request.RunID = RetryRunIdentifier(request.RunID, smallerTaskRetryRunSuffix)
	request.Prompt = SmallerTaskPromptLine + "\n" + request.Prompt
	if request.MaxTurns == 0 || request.MaxTurns > 1 {
		request.MaxTurns = 1
	}
	return request
}

// FirstEventRunIdentifier is the run id a retry saves its events under: the id the first try saved them under.
// A retry of a retry keeps it, so every attempt of one model call lands under one run id.
func FirstEventRunIdentifier(eventRunID string, runID string) string {
	if eventRunID != "" {
		return eventRunID
	}
	return runID
}

// RetryRunIdentifier names the run of one retry: the original run id plus the retry's suffix. When the whole id
// would be longer than the core allows, the original id is cut and a short hash of the full name is added before
// the suffix, so two different retry chains never get the same id. The suffix always stays whole.
// A blank run id stays blank, so the core's run id check names the same problem as for the first try.
func RetryRunIdentifier(runID string, suffix string) string {
	if runID == "" {
		return ""
	}
	fullName := runID + suffix
	if len(fullName) <= maxRunIdentifierLength {
		return fullName
	}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(fullName)) // a hash write never fails
	hashPart := "-" + fmt.Sprintf("%08x", hash.Sum32())
	return runID[:maxRunIdentifierLength-len(suffix)-len(hashPart)] + hashPart + suffix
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
