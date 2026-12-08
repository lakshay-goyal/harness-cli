package adapters

import (
	"context"
	"errors"
	"sync"
	"time"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
	"harness_cli/internal/sidecar"
)

// ToolCallDecider answers one agent tool call. S08's ToolGateService satisfies it.
type ToolCallDecider interface {
	DecideToolCall(request models.ToolCallRequest) models.ToolCallDecision
}

// SidecarStarter starts one sidecar process whose notifications and requests go to handlers.
type SidecarStarter interface {
	// Language returns sidecar.LanguageTypeScript or sidecar.LanguagePython.
	Language() string
	// StartSidecar starts the process, says hello, and returns the running client.
	StartSidecar(ctx context.Context, handlers sidecar.Handlers) (sidecar.Client, error)
}

// ClosableCoreAdapter is a CoreAdapter that may own a child process, which Close stops.
type ClosableCoreAdapter interface {
	CoreAdapter
	// Close stops the child process, if any. A second Close returns nil.
	Close(ctx context.Context) error
}

// Codes used in ErrorData.Code of the error events this adapter emits.
const (
	SidecarEventRejectedCode = "sidecar_event_rejected"
	AbortFailedCode          = "abort_failed"
)

// The wire names of the protocol (S09 §4.2) and the adapter's own limits.
const (
	methodAgentRun            = "agent.run"
	methodAgentFork           = "agent.fork"
	methodAgentAbort          = "agent.abort"
	notificationAgentEvent    = "agent.event"
	requestGateDecideToolCall = "gate.decide_tool_call"
	abortCallTimeout          = 5 * time.Second
	failedRunSessionPrefix    = "sidecar-failed-"
	maxRejectedTypeRunes      = 40
	unknownErrorCode          = "sidecar_error"
)

// sidecarCoreAdapter runs agents in a sidecar host. Two mutexes keep it safe (ADR 0005):
// startMutex guards starting and closing the client; stateMutex guards the active runs and every sink call
// a handler makes. Handlers run on the sidecar's reader goroutine and never take startMutex, so they can
// never wait on a start that is itself waiting for the host's hello.
type sidecarCoreAdapter struct {
	starter    SidecarStarter
	decider    ToolCallDecider
	startMutex sync.Mutex // guards client and closed
	client     sidecar.Client
	closed     bool
	stateMutex sync.Mutex // guards activeRuns and every handler-side sink call
	activeRuns map[string]*activeRun
}

// activeRun is what Forge keeps about one run while agent.run is pending. Only Forge's own values are kept,
// so the gate never trusts the host's claims about the phase or the profile.
type activeRun struct {
	runID, phase, profileName string
	allowedTools              []string
	sink                      EventSink
	cancelCall                context.CancelFunc
	sinkError                 error // first emit failure inside a handler
}

// NewSidecarCoreAdapter returns a core that runs agents in a sidecar host. The sidecar starts on first use.
func NewSidecarCoreAdapter(starter SidecarStarter, decider ToolCallDecider) ClosableCoreAdapter {
	return &sidecarCoreAdapter{starter: starter, decider: decider, activeRuns: map[string]*activeRun{}}
}

// Run runs one agent call in the sidecar and sends every event of the run to sink.
func (adapter *sidecarCoreAdapter) Run(ctx context.Context, request AgentRunRequest, sink EventSink) (AgentRunResult, error) {
	// 1. Check the request. A bad request starts nothing and emits nothing.
	if err := guardRunRequest(request, sink); err != nil {
		return AgentRunResult{}, err
	}
	// 2. A context that is already done does nothing.
	if err := ctx.Err(); err != nil {
		return AgentRunResult{StopReason: StopReasonAborted}, err
	}
	// 3. Start the sidecar on first use, or reuse the running one.
	client, err := adapter.ensureClient(ctx)
	if err != nil {
		return AgentRunResult{}, err
	}

	// 4. Register the run, so host events and gate requests can find it, and emit run_started.
	callContext, cancelCall := context.WithCancel(ctx)
	defer cancelCall()
	run := newActiveRun(request, sink, cancelCall)
	if err := adapter.registerRun(run, request); err != nil {
		return AgentRunResult{StopReason: StopReasonError}, err
	}

	// 5. Ask the host to run the agent. No mutex is held while the call is pending.
	var wireResult agentRunWireResult
	callError := client.Call(callContext, methodAgentRun, toAgentRunParams(request, run.phase), &wireResult)

	// 6. Stop routing host messages to this run, and learn whether a handler's emit failed.
	handlerSinkError := adapter.unregisterRun(request.RunID)

	// 7. Decide how the run ended (§4.5).
	outcome := decideOutcome(ctx, request, wireResult, callError, handlerSinkError, adapter.starter.Language())

	// 8. When Forge stopped the run, tell the host to stop it too.
	var abortError error
	if outcome.sendAbort {
		abortError = sendAbort(ctx, client, request.RunID)
	}

	// 9. Emit the closing events, unless the sink already failed.
	if err := emitClosingEvents(sink, request, outcome, abortError); err != nil {
		return outcome.result, err
	}
	return outcome.result, outcome.err
}

// Fork asks the host for a new session that starts from an existing one, and returns the new session id.
func (adapter *sidecarCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	// 1. Check the session id, then that the context is still going.
	if err := guardSessionIdentifier(sessionID); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// 2. Start the sidecar on first use, or reuse the running one.
	client, err := adapter.ensureClient(ctx)
	if err != nil {
		return "", err
	}
	// 3. Ask the host to fork the session.
	var forkResult agentForkWireResult
	if err := client.Call(ctx, methodAgentFork, agentForkParams{SessionID: sessionID}, &forkResult); err != nil {
		return "", coreErrorFrom(err)
	}
	// 4. The new id must be valid and differ from the one we gave.
	if err := guardForkedSessionIdentifier(adapter.starter.Language(), sessionID, forkResult.SessionID); err != nil {
		return "", err
	}
	return forkResult.SessionID, nil
}

// Close stops the running sidecar, if any. Later Run and Fork calls return ErrSidecarClosed.
func (adapter *sidecarCoreAdapter) Close(ctx context.Context) error {
	adapter.startMutex.Lock()
	defer adapter.startMutex.Unlock()

	if adapter.closed {
		return nil
	}
	adapter.closed = true
	if adapter.client == nil {
		return nil
	}
	client := adapter.client
	adapter.client = nil
	return client.Close(ctx)
}

// ensureClient returns the running sidecar, starting it with the adapter's own handlers when none runs (R02, R03).
// A failed start keeps nothing, so the next call tries again.
func (adapter *sidecarCoreAdapter) ensureClient(ctx context.Context) (sidecar.Client, error) {
	adapter.startMutex.Lock()
	defer adapter.startMutex.Unlock()

	if adapter.closed {
		return nil, apperrors.NewErrSidecarClosed(adapter.starter.Language())
	}
	if adapter.client != nil {
		return adapter.client, nil
	}
	// The process serves every later run too, so it must not stop when this caller's context ends.
	// The handshake is still bounded by the starter's own handshake timeout.
	client, err := adapter.starter.StartSidecar(context.WithoutCancel(ctx), adapter.handlers())
	if err != nil {
		return nil, err
	}
	if err := guardRequiredCapabilities(adapter.starter.Language(), client.Capabilities()); err != nil {
		return nil, closeRefusedClient(ctx, client, err)
	}
	adapter.client = client
	return client, nil
}

// closeRefusedClient closes a host that was refused, and returns the refusal (joined with a close failure, if any).
func closeRefusedClient(ctx context.Context, client sidecar.Client, refusal error) error {
	if closeError := client.Close(ctx); closeError != nil {
		return errors.Join(refusal, closeError)
	}
	return refusal
}

// newActiveRun builds the record of one run from Forge's own request.
func newActiveRun(request AgentRunRequest, sink EventSink, cancelCall context.CancelFunc) *activeRun {
	return &activeRun{
		runID:        request.RunID,
		phase:        phaseForProfile(request.ProfileName),
		profileName:  request.ProfileName,
		allowedTools: request.AllowedTools,
		sink:         sink,
		cancelCall:   cancelCall,
	}
}

// registerRun adds the run and emits run_started while stateMutex is held, so no host event of this run can
// reach the sink before run_started or at the same time (R06, R07, R23). A failed emit registers nothing.
func (adapter *sidecarCoreAdapter) registerRun(run *activeRun, request AgentRunRequest) error {
	adapter.stateMutex.Lock()
	defer adapter.stateMutex.Unlock()

	if err := guardRunIsNotActive(adapter.activeRuns, run.runID); err != nil {
		return err
	}
	runStarted, err := newEvent(run.runID, EventTypeRunStarted, RunStartedData{
		ProfileName: request.ProfileName, Model: request.Model, ResumeSessionID: request.ResumeSessionID,
	})
	if err != nil {
		return err
	}
	if err := run.sink.Emit(runStarted); err != nil {
		return err
	}
	adapter.activeRuns[run.runID] = run
	return nil
}

// unregisterRun removes the run, so no handler touches it again, and returns the first emit failure of a handler.
func (adapter *sidecarCoreAdapter) unregisterRun(runID string) error {
	adapter.stateMutex.Lock()
	defer adapter.stateMutex.Unlock()

	run, found := adapter.activeRuns[runID]
	if !found {
		return nil
	}
	delete(adapter.activeRuns, runID)
	return run.sinkError
}

// runOutcome is how one run ended: what Run returns and what it still has to do.
type runOutcome struct {
	result            AgentRunResult
	err               error
	sendAbort         bool   // Forge stopped the run, so the host must be told
	sinkBroken        bool   // a handler's emit failed: no further events at all
	errorEvent        bool   // emit an error event for err before usage
	recordedSessionID string // the session id in run_finished
}

// decideOutcome picks the first matching row of the outcome table (§4.5).
func decideOutcome(ctx context.Context, request AgentRunRequest, wireResult agentRunWireResult, callError error, handlerSinkError error, language string) runOutcome {
	// Row 1: a handler's emit failed. The sink is broken, so nothing more is emitted.
	if handlerSinkError != nil {
		return runOutcome{result: AgentRunResult{StopReason: StopReasonError}, err: handlerSinkError, sendAbort: true, sinkBroken: true}
	}
	// Rows 2 and 3: the host returned a result, valid or not.
	if callError == nil {
		return resultOutcome(request, wireResult, language)
	}
	// Row 4: the caller cancelled, or its deadline passed. This is not an error of the run itself.
	if ctx.Err() != nil {
		outcome := failedRunOutcome(request, callError, StopReasonAborted, ctx.Err())
		outcome.sendAbort = true
		outcome.errorEvent = false
		return outcome
	}
	// Rows 5 to 8: the host answered with an error.
	return hostErrorOutcome(request, callError)
}

// resultOutcome is row 2 (a valid result) or row 3 (a result that breaks R09).
func resultOutcome(request AgentRunRequest, wireResult agentRunWireResult, language string) runOutcome {
	problem := agentRunResultProblem(wireResult, request)
	if problem != "" {
		return failedRunOutcome(request, nil, StopReasonError, apperrors.NewErrSidecarProtocolViolation(language, problem))
	}
	result := toAgentRunResult(wireResult, request.Model)
	return runOutcome{result: result, recordedSessionID: result.SessionID}
}

// hostErrorOutcome maps a host error to its stop reason and the error Run returns (rows 5 to 8, R19).
func hostErrorOutcome(request AgentRunRequest, callError error) runOutcome {
	var budgetError *apperrors.ErrSidecarBudgetExceeded
	if errors.As(callError, &budgetError) {
		return failedRunOutcome(request, callError, StopReasonBudget, nil)
	}
	var abortedError *apperrors.ErrSidecarRunAborted
	if errors.As(callError, &abortedError) {
		return failedRunOutcome(request, callError, StopReasonAborted, callError)
	}
	return failedRunOutcome(request, callError, StopReasonError, coreErrorFrom(callError))
}

// failedRunOutcome builds the outcome of a run that ended without a valid result (R18). Session id, usage and
// text come from the partial result in the host error's data when it is usable; otherwise the usage is zero and
// run_finished records the resumed session id, or sidecar-failed-<run id>. The stop reason is always the row's.
func failedRunOutcome(request AgentRunRequest, callError error, stopReason string, returnedError error) runOutcome {
	outcome := runOutcome{
		result:            AgentRunResult{StopReason: stopReason, Usage: Usage{Model: request.Model}},
		err:               returnedError,
		errorEvent:        returnedError != nil,
		recordedSessionID: placeholderSessionID(request),
	}
	partialResult, usable := partialResultFrom(callError, request.Model)
	if usable {
		partialResult.StopReason = stopReason
		outcome.result = partialResult
		outcome.recordedSessionID = partialResult.SessionID
	}
	return outcome
}

// placeholderSessionID is the session id a run without a usable result is recorded under.
func placeholderSessionID(request AgentRunRequest) string {
	if request.ResumeSessionID != "" {
		return request.ResumeSessionID
	}
	return failedRunSessionPrefix + request.RunID
}

// coreErrorFrom turns the host's upstream error into the same ErrCoreUpstream every core returns (D11).
// Any other error is returned unchanged.
func coreErrorFrom(callError error) error {
	var upstreamError *apperrors.ErrSidecarUpstream
	if errors.As(callError, &upstreamError) {
		return apperrors.NewErrCoreUpstream(upstreamError.Message)
	}
	return callError
}

// sendAbort tells the host to stop the run. It uses a fresh context, because the caller's may be cancelled,
// and waits at most abortCallTimeout. The host may ignore it (D08).
func sendAbort(ctx context.Context, client sidecar.Client, runID string) error {
	abortContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortCallTimeout)
	defer cancel()

	var abortResult agentAbortWireResult
	return client.Call(abortContext, methodAgentAbort, agentAbortParams{RunID: runID}, &abortResult)
}

// emitClosingEvents emits, in order: abort_failed (when the abort failed), the run's error, usage and
// run_finished (R08, R18, R20). It stops at the first sink failure and returns it.
// With a broken sink it emits nothing: a failed abort then has nowhere to be recorded, and the sink error
// that Run returns is what the caller must act on.
func emitClosingEvents(sink EventSink, request AgentRunRequest, outcome runOutcome, abortError error) error {
	if outcome.sinkBroken {
		return nil
	}
	events, err := closingEvents(request, outcome, abortError)
	if err != nil {
		return err
	}
	for _, event := range events {
		if err := sink.Emit(event); err != nil {
			return err
		}
	}
	return nil
}

// closingEvents builds the closing events of one run.
func closingEvents(request AgentRunRequest, outcome runOutcome, abortError error) ([]Event, error) {
	payloads := []eventPayload{}
	if abortError != nil {
		payloads = append(payloads, eventPayload{eventType: EventTypeError, payload: ErrorData{Message: "agent.abort failed: " + abortError.Error(), Code: AbortFailedCode}})
	}
	if outcome.errorEvent {
		payloads = append(payloads, eventPayload{eventType: EventTypeError, payload: ErrorData{Message: outcome.err.Error(), Code: errorCodeOf(outcome.err)}})
	}
	payloads = append(payloads,
		eventPayload{eventType: EventTypeUsage, payload: UsageData{Usage: outcome.result.Usage}},
		eventPayload{eventType: EventTypeRunFinished, payload: RunFinishedData{
			ProfileName: request.ProfileName, SessionID: outcome.recordedSessionID, ResumedFromSessionID: request.ResumeSessionID,
			StopReason: outcome.result.StopReason, NumTurns: outcome.result.NumTurns, Usage: outcome.result.Usage,
		}},
	)
	return eventsOf(request.RunID, payloads)
}

// eventPayload is one event still to be encoded: its type and its payload.
type eventPayload struct {
	eventType string
	payload   any
}

// eventsOf encodes the payloads, in order, into events of the run.
func eventsOf(runID string, payloads []eventPayload) ([]Event, error) {
	events := []Event{}
	for _, payload := range payloads {
		event, err := newEvent(runID, payload.eventType, payload.payload)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

// errorCodeOf returns the error's machine-readable code, or "sidecar_error" when it has none.
func errorCodeOf(err error) string {
	var errorCoder apperrors.ErrorCoder
	if errors.As(err, &errorCoder) {
		return errorCoder.ErrorCode()
	}
	return unknownErrorCode
}
