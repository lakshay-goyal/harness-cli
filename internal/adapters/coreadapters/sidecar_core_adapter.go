package coreadapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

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
	requestToolCall           = "tool.call"
	forgeMCPToolPrefix        = "mcp__forge__"
	abortCallTimeout          = 5 * time.Second
	failedRunSessionPrefix    = "sidecar-failed-"
	maxRejectedTypeRunes      = 40
	unknownErrorCode          = "sidecar_error"
)

// Gate decision words in gate_decision events, and the reasons of the adapter's own denies.
const (
	gateDecisionAllow            = "allow"
	gateDecisionDeny             = "deny"
	gateDecisionCapture          = "capture"
	methodField                  = "method"
	unknownRequestReason         = "is not a request Forge answers"
	unreadableGateRequestReason  = "the gate request could not be read"
	inactiveRunGateReason        = "the run is not active"
	decisionNotRecordedReason    = "the decision could not be recorded"
	gateMisconfiguredReason      = "no tool-call gate is configured"
	toolNotAllowedReasonTemplate = "%s is not one of the run's allowed tools"
	structuredOutputToolName     = "StructuredOutput"
	structuredOutputReason       = "StructuredOutput returns the run's answer to its output schema"
	rejectedEventMessageTemplate = "dropped a %q event from the sidecar: %s"
)

// sidecarCoreAdapter runs agents in a sidecar host. Two mutexes keep it safe (ADR 0005):
// startMutex guards starting and closing the client; stateMutex guards the active runs and every sink call
// a handler makes. Handlers run on the sidecar's reader goroutine and never take startMutex, so they can
// never wait on a start that is itself waiting for the host's hello.
type sidecarCoreAdapter struct {
	starter    types.SidecarStarter
	decider    types.ToolCallDecider
	pricer     types.RunUsagePricer // nil leaves the cost figure of the sidecar as it is
	startMutex sync.Mutex           // guards client and closed
	client     types.Client
	closed     bool
	stateMutex sync.Mutex // guards activeRuns and every handler-side sink call
	activeRuns map[string]*activeRun
}

// activeRun is what Forge keeps about one run while agent.run is pending. Only Forge's own values are kept,
// so the gate never trusts the host's claims about the phase or the profile.
type activeRun struct {
	runID, phase, profileName string
	eventRunID                string // the run id every event of this run is saved under
	allowedTools              []string
	readAllowlist             []string
	wantsStructuredOutput     bool // the run sent an output schema
	budget                    types.ToolCallBudget
	toolExecutor              types.AgentToolExecutor
	callContext               context.Context //nolint:containedctx // the live agent.run call context, cancelled on abort or return
	toolAuth                  map[string]int
	sink                      types.EventSink
	cancelCall                context.CancelFunc
	sinkError                 error // first emit failure inside a handler
}

// NewSidecarCoreAdapter returns a core that runs agents in a sidecar host. The sidecar starts on first use.
func NewSidecarCoreAdapter(starter types.SidecarStarter, decider types.ToolCallDecider) types.ClosableCoreAdapter {
	return NewSidecarCoreAdapterWithPricer(starter, decider, nil)
}

// NewSidecarCoreAdapterWithPricer is NewSidecarCoreAdapter with the pricer that works out what every run cost. The
// sidecar's own cost figure has Claude prices only, so production always passes one.
func NewSidecarCoreAdapterWithPricer(starter types.SidecarStarter, decider types.ToolCallDecider, pricer types.RunUsagePricer) types.ClosableCoreAdapter {
	return &sidecarCoreAdapter{starter: starter, decider: decider, pricer: pricer, activeRuns: map[string]*activeRun{}}
}

// The JSON shapes the sidecar core adapter sends and accepts (S09 §4.2). They use the wire's snake_case names,
// including the "_json" suffix, so they are kept apart from AgentRunRequest and AgentRunResult.

// agentRunParams are the params of agent.run.
type agentRunParams struct {
	RunID              string          `json:"run_id"`
	Phase              string          `json:"phase"`
	ProfileName        string          `json:"profile_name"`
	SystemPrompt       string          `json:"system_prompt,omitempty"`
	Prompt             string          `json:"prompt"`
	Model              string          `json:"model"`
	AllowedTools       []string        `json:"allowed_tools"`   // never null: [] when empty
	WriteAllowlist     []string        `json:"write_allowlist"` // never null: [] when empty
	MaxTurns           int             `json:"max_turns,omitempty"`
	TokenBudget        int             `json:"token_budget,omitempty"`
	OutputSchemaJSON   json.RawMessage `json:"output_schema_json,omitempty"`
	ResumeSessionID    string          `json:"resume_session_id,omitempty"`
	WorkingDirectory   string          `json:"working_directory"`
	ThinkingLevel      string          `json:"thinking_level,omitempty"`
	ThinkingTokenLimit int             `json:"thinking_token_limit,omitempty"`
}

// errorReasonAnswerFormat is the error_reason of a model that used up the SDK's tries for an answer in the asked JSON form.
const errorReasonAnswerFormat = "answer_format"

// agentRunWireResult is the result of agent.run, and the partial result a host puts in error.data.
type agentRunWireResult struct {
	SessionID            string          `json:"session_id"`
	FinalText            string          `json:"final_text"`
	StructuredOutputJSON json.RawMessage `json:"structured_output_json,omitempty"`
	Usage                types.Usage     `json:"usage"`
	StopReason           string          `json:"stop_reason"`
	NumTurns             int             `json:"num_turns"`
	ErrorReason          string          `json:"error_reason"`
}

// errorWithData is the method S09's remote errors have, which returns the response's error.data.
type errorWithData interface {
	ErrorData() json.RawMessage
}

// agentForkParams are the params of agent.fork.
type agentForkParams struct {
	SessionID string `json:"session_id"`
}

// agentForkWireResult is the result of agent.fork.
type agentForkWireResult struct {
	SessionID string `json:"session_id"`
}

// agentAbortParams are the params of agent.abort.
type agentAbortParams struct {
	RunID string `json:"run_id"`
}

// agentAbortWireResult is the result of agent.abort. aborted false is not a failure. Usage is what the host counted
// before it stopped the run, or nil when it counted nothing.
type agentAbortWireResult struct {
	Aborted bool         `json:"aborted"`
	Usage   *types.Usage `json:"usage,omitempty"`
}

// agentEventParams are the params of an agent.event notification.
type agentEventParams struct {
	RunID string         `json:"run_id"`
	Event agentWireEvent `json:"event"`
}

// agentWireEvent is the event inside agent.event. The host's "at" is ignored: the event log stamps it.
type agentWireEvent struct {
	RunID string          `json:"run_id"`
	Type  string          `json:"type"`
	Data  json.RawMessage `json:"data"`
}

// gateRequestParams are the params of a gate.decide_tool_call request.
type gateRequestParams struct {
	RunID       string          `json:"run_id"`
	Phase       string          `json:"phase"`
	ProfileName string          `json:"profile_name"`
	ToolName    string          `json:"tool_name"`
	InputJSON   json.RawMessage `json:"input_json"`
	TargetPath  string          `json:"target_path,omitempty"`
	EffectClass string          `json:"effect_class,omitempty"`
}

// Run runs one agent call in the sidecar and sends every event of the run to sink.
func (adapter *sidecarCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	// 1. Check the request. A bad request starts nothing and emits nothing.
	if err := guardRunRequest(request, sink); err != nil {
		return types.AgentRunResult{}, err
	}
	// 2. A context that is already done does nothing.
	if err := ctx.Err(); err != nil {
		return types.AgentRunResult{StopReason: StopReasonAborted}, err
	}
	// 3. Start the sidecar on first use, or reuse the running one.
	client, err := adapter.ensureClient(ctx)
	if err != nil && ctx.Err() != nil {
		return types.AgentRunResult{StopReason: StopReasonAborted}, err
	}
	if err != nil {
		return types.AgentRunResult{}, err
	}

	// 4. Register the run, so host events and gate requests can find it, and emit run_started.
	callContext, cancelCall := context.WithCancel(ctx)
	defer cancelCall()
	run := newActiveRun(callContext, request, sink, cancelCall)
	if err := adapter.registerRun(run, request); err != nil {
		return types.AgentRunResult{StopReason: StopReasonError}, err
	}

	// 5. Ask the host to run the agent. No mutex is held while the call is pending.
	var wireResult agentRunWireResult
	callError := client.Call(callContext, methodAgentRun, toAgentRunParams(request, run.phase), &wireResult)

	// 6. Stop routing host messages to this run, and learn whether a handler's emit failed.
	handlerSinkError := adapter.unregisterRun(request.RunID)

	// 7. Decide how the run ended (§4.5).
	outcome := decideOutcome(ctx, request, wireResult, callError, handlerSinkError, adapter.starter.Language())

	// 8. When Forge stopped the run, tell the host to stop it too. Then work out what the run cost.
	abortError := adapter.abortAndPrice(ctx, client, request, &outcome)

	// 9. Emit the closing events, unless the sink already failed.
	if err := emitClosingEvents(sink, request, outcome, abortError); err != nil {
		return outcome.result, err
	}
	return outcome.result, outcome.err
}

// abortAndPrice tells the host to stop a run that Forge stopped, takes the usage it counted so far, and prices the usage
// from what OpenRouter charged and, for the rest, from the list prices. It returns the error of the abort, if any.
func (adapter *sidecarCoreAdapter) abortAndPrice(ctx context.Context, client types.Client, request types.AgentRunRequest, outcome *runOutcome) error {
	var abortError error
	if outcome.sendAbort {
		var countedUsage *types.Usage
		countedUsage, abortError = sendAbort(ctx, client, request.RunID)
		outcome.result.Usage = usageOfStoppedRun(outcome.result.Usage, countedUsage, request.Model)
	}
	if adapter.pricer != nil {
		outcome.result.Usage = adapter.pricer.PriceReportedUsage(ctx, outcome.result.Usage, request.ResumeSessionID)
	}
	return abortError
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
	// 5. The new session counts its tokens from zero; the pricer must know that before its first run.
	if adapter.pricer != nil {
		adapter.pricer.RecordForkedSession(sessionID, forkResult.SessionID)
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
	return adapter.forgetClient(ctx)
}

// forgetClient closes the current client, if any, and keeps none. The caller holds startMutex.
func (adapter *sidecarCoreAdapter) forgetClient(ctx context.Context) error {
	if adapter.client == nil {
		return nil
	}
	client := adapter.client
	adapter.client = nil
	return client.Close(ctx)
}

// brokenReporter is the method of the real sidecar client that says that no later call can work.
type brokenReporter interface {
	Broken() bool
}

// isBroken reports whether the client's process is gone or its message stream cannot be trusted any more.
// One failed call is not enough: other runs may still use the same process.
func isBroken(client types.Client) bool {
	reporter, canTell := client.(brokenReporter)
	return canTell && reporter.Broken()
}

// ensureClient returns the running sidecar, starting it with the adapter's own handlers when none runs (R02, R03).
// A sidecar that crashed or broke the protocol is replaced by a new process. That happens only here, so a run that
// failed is never repeated, and a late error of the old client can never touch the new one.
// A failed start keeps nothing, so the next call tries again.
func (adapter *sidecarCoreAdapter) ensureClient(ctx context.Context) (types.Client, error) {
	adapter.startMutex.Lock()
	defer adapter.startMutex.Unlock()

	if adapter.closed {
		return nil, sharederrors.NewErrSidecarClosed(adapter.starter.Language())
	}
	// The caller may have been cancelled while it waited for the mutex, for example during the slow start of another run.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if adapter.client != nil && !isBroken(adapter.client) {
		return adapter.client, nil
	}
	if err := adapter.forgetClient(ctx); err != nil {
		return nil, err
	}
	// The process serves every later run too, so it must not stop when this caller's context ends.
	// The handshake is still bounded by the starter's own handshake timeout.
	client, err := adapter.starter.StartSidecar(context.WithoutCancel(ctx), adapter.handlers())
	if err != nil {
		return nil, err
	}
	if err := guardRequiredCapabilities(adapter.starter.Language(), client.Capabilities()); err != nil {
		logCapabilityRefusal(adapter.starter, err)
		return nil, closeRefusedClient(ctx, client, err)
	}
	adapter.client = client
	return client, nil
}

// SupportsCustomTools reports whether the started sidecar host announced in-process custom tools support.
func (adapter *sidecarCoreAdapter) SupportsCustomTools(ctx context.Context) bool {
	client, err := adapter.ensureClient(ctx)
	if err != nil {
		return false
	}
	return client.Hello().CustomTools
}

// logCapabilityRefusal writes the technical method name to the log while the user sees only the setup fix.
func logCapabilityRefusal(starter types.SidecarStarter, err error) {
	loggerHolder, hasLogger := starter.(interface{ Logger() *slog.Logger })
	if !hasLogger || loggerHolder.Logger() == nil {
		return
	}
	var capabilityError *sharederrors.ErrCapabilityNotSupported
	if errors.As(err, &capabilityError) {
		loggerHolder.Logger().Warn("the sidecar does not offer a required method", "language", capabilityError.Language, "capability", capabilityError.Capability)
	}
}

// closeRefusedClient closes a host that was refused, and returns the refusal (joined with a close failure, if any).
func closeRefusedClient(ctx context.Context, client types.Client, refusal error) error {
	if closeError := client.Close(ctx); closeError != nil {
		return errors.Join(refusal, closeError)
	}
	return refusal
}

// newActiveRun builds the record of one run from Forge's own request.
func newActiveRun(callContext context.Context, request types.AgentRunRequest, sink types.EventSink, cancelCall context.CancelFunc) *activeRun {
	return &activeRun{
		runID:                 request.RunID,
		eventRunID:            EventRunIDOf(request),
		phase:                 phaseForProfile(request.ProfileName),
		profileName:           request.ProfileName,
		allowedTools:          request.AllowedTools,
		readAllowlist:         request.ReadAllowlist,
		wantsStructuredOutput: len(request.OutputSchemaJSON) > 0,
		budget:                request.ToolBudget,
		toolExecutor:          request.ToolExecutor,
		callContext:           callContext,
		toolAuth:              map[string]int{},
		sink:                  sink,
		cancelCall:            cancelCall,
	}
}

// registerRun adds the run and emits run_started while stateMutex is held, so no host event of this run can
// reach the sink before run_started or at the same time (R06, R07, R23). A failed emit registers nothing.
func (adapter *sidecarCoreAdapter) registerRun(run *activeRun, request types.AgentRunRequest) error {
	adapter.stateMutex.Lock()
	defer adapter.stateMutex.Unlock()

	if err := guardRunIsNotActive(adapter.activeRuns, run.runID); err != nil {
		return err
	}
	runStarted, err := eventadapters.NewEvent(run.eventRunID, eventadapters.EventTypeRunStarted, types.RunStartedData{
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

// toAgentRunParams turns a run request into agent.run params. The phase comes from the profile, never from the caller.
// The model goes out as an OpenRouter id (claude-opus-5-5 → anthropic/claude-opus-5.5), because the sidecar's SDK
// talks to OpenRouter (ADR 0008).
func toAgentRunParams(request types.AgentRunRequest, phase string) agentRunParams {
	return agentRunParams{
		RunID:              request.RunID,
		Phase:              phase,
		ProfileName:        request.ProfileName,
		SystemPrompt:       request.SystemPrompt,
		Prompt:             request.Prompt,
		Model:              openrouteradapters.ToOpenRouterModel(request.Model),
		AllowedTools:       emptyListWhenNil(request.AllowedTools),
		WriteAllowlist:     emptyListWhenNil(request.WriteAllowlist),
		MaxTurns:           request.MaxTurns,
		TokenBudget:        request.TokenBudget,
		OutputSchemaJSON:   request.OutputSchemaJSON,
		ResumeSessionID:    request.ResumeSessionID,
		WorkingDirectory:   request.WorkingDirectory,
		ThinkingLevel:      request.ThinkingLevel,
		ThinkingTokenLimit: request.ThinkingTokenLimit,
	}
}

// emptyListWhenNil returns an empty list for nil, so the wire gets [] instead of null.
func emptyListWhenNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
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
	result            types.AgentRunResult
	err               error
	sendAbort         bool   // Forge stopped the run, so the host must be told
	sinkBroken        bool   // a handler's emit failed: no further events at all
	errorEvent        bool   // emit an error event for err before usage
	recordedSessionID string // the session id in run_finished
}

// decideOutcome picks the first matching row of the outcome table (§4.5).
func decideOutcome(ctx context.Context, request types.AgentRunRequest, wireResult agentRunWireResult, callError error, handlerSinkError error, language string) runOutcome {
	// Row 1: a handler's emit failed. The sink is broken, so nothing more is emitted.
	if handlerSinkError != nil {
		return runOutcome{result: types.AgentRunResult{StopReason: StopReasonError}, err: handlerSinkError, sendAbort: true, sinkBroken: true}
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
func resultOutcome(request types.AgentRunRequest, wireResult agentRunWireResult, language string) runOutcome {
	problem := agentRunResultProblem(wireResult, request)
	if problem != "" {
		return failedRunOutcome(request, nil, StopReasonError, sharederrors.NewErrSidecarProtocolViolation(language, problem))
	}
	result := toAgentRunResult(wireResult, request.Model, request.ResumeSessionID)
	return runOutcome{result: result, recordedSessionID: result.SessionID}
}

// toAgentRunResult turns a checked wire result into an AgentRunResult. A blank usage model takes the request's model.
func toAgentRunResult(wireResult agentRunWireResult, requestModel string, resumeSessionID string) types.AgentRunResult {
	usage := eventadapters.UsageWithModel(usageWithForgeModel(wireResult.Usage, requestModel), requestModel)
	if resumeSessionID == "" && len(usage.SessionModels) > 0 {
		thinkingTokens := 0
		allKnown := true
		for _, sessionModel := range usage.SessionModels {
			if !sessionModel.ThinkingTokensKnown {
				allKnown = false
				break
			}
			thinkingTokens += sessionModel.ThinkingTokens
		}
		if allKnown {
			usage.ThinkingTokens = thinkingTokens
			usage.ThinkingTokensKnown = true
		}
	}
	return types.AgentRunResult{
		SessionID:            wireResult.SessionID,
		FinalText:            wireResult.FinalText,
		StructuredOutputJSON: presentJSONOrNil(wireResult.StructuredOutputJSON),
		Usage:                usage,
		StopReason:           wireResult.StopReason,
		NumTurns:             wireResult.NumTurns,
	}
}

// usageWithForgeModel gives back the Forge id when the sidecar reports the OpenRouter id it was sent, so the
// price table (keyed by Forge ids) still finds the model.
func usageWithForgeModel(usage types.Usage, requestModel string) types.Usage {
	if usage.Model != "" && usage.Model == openrouteradapters.ToOpenRouterModel(requestModel) {
		usage.Model = requestModel
	}
	return usage
}

// presentJSONOrNil returns nil for absent or null JSON, else the JSON unchanged.
func presentJSONOrNil(rawJSON json.RawMessage) json.RawMessage {
	if isMissingJSON(rawJSON) {
		return nil
	}
	return rawJSON
}

// isMissingJSON reports whether raw JSON is absent or the literal null.
func isMissingJSON(rawJSON json.RawMessage) bool {
	trimmedJSON := strings.TrimSpace(string(rawJSON))
	return trimmedJSON == "" || trimmedJSON == "null"
}

// hostErrorOutcome maps a host error to its stop reason and the error Run returns (rows 5 to 8, R19).
func hostErrorOutcome(request types.AgentRunRequest, callError error) runOutcome {
	var budgetError *sharederrors.ErrSidecarBudgetExceeded
	if errors.As(callError, &budgetError) {
		return failedRunOutcome(request, callError, StopReasonBudget, nil)
	}
	var abortedError *sharederrors.ErrSidecarRunAborted
	if errors.As(callError, &abortedError) {
		return failedRunOutcome(request, callError, StopReasonAborted, callError)
	}
	return failedRunOutcome(request, callError, StopReasonError, coreErrorFrom(callError))
}

// failedRunOutcome builds the outcome of a run that ended without a valid result (R18). Session id, usage and
// text come from the partial result in the host error's data when it is usable; otherwise the usage is zero and
// run_finished records the resumed session id, or sidecar-failed-<run id>. The stop reason is always the row's.
func failedRunOutcome(request types.AgentRunRequest, callError error, stopReason string, returnedError error) runOutcome {
	outcome := runOutcome{
		result:            types.AgentRunResult{StopReason: stopReason, Usage: types.Usage{Model: request.Model}},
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

// partialResultFrom reads the partial result a host put in the error's data (-32002/-32003/-32004).
// It reports false when there is no data, the data cannot be read, or its session id or usage breaks the rules.
func partialResultFrom(callError error, requestModel string) (types.AgentRunResult, bool) {
	var dataError errorWithData
	if !errors.As(callError, &dataError) {
		return types.AgentRunResult{}, false
	}
	var wireResult agentRunWireResult
	if err := json.Unmarshal(dataError.ErrorData(), &wireResult); err != nil {
		return types.AgentRunResult{}, false
	}
	if partialResultProblem(wireResult) != "" {
		return types.AgentRunResult{}, false
	}
	return toAgentRunResult(wireResult, requestModel, ""), true
}

// placeholderSessionID is the session id a run without a usable result is recorded under.
func placeholderSessionID(request types.AgentRunRequest) string {
	if request.ResumeSessionID != "" {
		return request.ResumeSessionID
	}
	return failedRunSessionPrefix + request.RunID
}

// coreErrorFrom turns the host's upstream error into the same ErrCoreUpstream every core returns (D11).
// Any other error is returned unchanged.
func coreErrorFrom(callError error) error {
	var upstreamError *sharederrors.ErrSidecarUpstream
	if !errors.As(callError, &upstreamError) {
		return callError
	}
	if answerFormatFailed(upstreamError.Data) {
		return sharederrors.NewErrCoreAnswerFormat(upstreamError.Message)
	}
	return sharederrors.NewErrCoreUpstream(upstreamError.Message)
}

// answerFormatFailed reports whether the host says that only the form of the answer was wrong. Data that is missing or
// cannot be read says nothing, so the failure stays an ordinary one.
func answerFormatFailed(errorData json.RawMessage) bool {
	var wireResult agentRunWireResult
	if err := json.Unmarshal(errorData, &wireResult); err != nil {
		return false
	}
	return wireResult.ErrorReason == errorReasonAnswerFormat
}

// sendAbort tells the host to stop the run. It uses a fresh context, because the caller's may be cancelled,
// and waits at most abortCallTimeout. The host may ignore it (D08). It returns the usage the host counted so far, or nil.
func sendAbort(ctx context.Context, client types.Client, runID string) (*types.Usage, error) {
	abortContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortCallTimeout)
	defer cancel()

	var abortResult agentAbortWireResult
	if err := client.Call(abortContext, methodAgentAbort, agentAbortParams{RunID: runID}, &abortResult); err != nil {
		return nil, err
	}
	return abortResult.Usage, nil
}

// usageOfStoppedRun returns the usage of a run Forge stopped: the one the run itself reported, else the one the host
// counted until the abort. A counted usage that breaks the rules is ignored.
func usageOfStoppedRun(reportedUsage types.Usage, countedUsage *types.Usage, requestModel string) types.Usage {
	hasReportedTokens := reportedUsage.InputTokens+reportedUsage.OutputTokens+reportedUsage.CacheReadTokens+reportedUsage.CacheWriteTokens > 0
	if hasReportedTokens || countedUsage == nil || !isValidUsage(*countedUsage) {
		return reportedUsage
	}
	return eventadapters.UsageWithModel(usageWithForgeModel(*countedUsage, requestModel), requestModel)
}

// emitClosingEvents emits, in order: abort_failed (when the abort failed), the run's error, usage and
// run_finished (R08, R18, R20). It stops at the first sink failure and returns it.
// With a broken sink it emits nothing: a failed abort then has nowhere to be recorded, and the sink error
// that Run returns is what the caller must act on.
func emitClosingEvents(sink types.EventSink, request types.AgentRunRequest, outcome runOutcome, abortError error) error {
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
func closingEvents(request types.AgentRunRequest, outcome runOutcome, abortError error) ([]types.Event, error) {
	payloads := []eventPayload{}
	if abortError != nil {
		payloads = append(payloads, eventPayload{eventType: eventadapters.EventTypeError, payload: types.ErrorData{Message: "agent.abort failed: " + abortError.Error(), Code: AbortFailedCode}})
	}
	if outcome.errorEvent {
		payloads = append(payloads, eventPayload{eventType: eventadapters.EventTypeError, payload: types.ErrorData{Message: outcome.err.Error(), Code: errorCodeOf(outcome.err)}})
	}
	payloads = append(payloads,
		eventPayload{eventType: eventadapters.EventTypeUsage, payload: types.UsageData{Usage: outcome.result.Usage}},
		eventPayload{eventType: eventadapters.EventTypeRunFinished, payload: types.RunFinishedData{
			ProfileName: request.ProfileName, SessionID: outcome.recordedSessionID, ResumedFromSessionID: request.ResumeSessionID,
			StopReason: outcome.result.StopReason, NumTurns: outcome.result.NumTurns, Usage: outcome.result.Usage,
			RunCostUSD:     knownCostOrNil(outcome.result.Usage.CostUSD, outcome.result.Usage.CostSource),
			SessionCostUSD: knownCostOrNil(outcome.result.Usage.SessionCostUSD, outcome.result.Usage.SessionCostSource),
		}},
	)
	return eventsOf(EventRunIDOf(request), payloads)
}

// knownCostOrNil returns the cost Forge worked out, or nil (null in the event) when nobody knows it.
func knownCostOrNil(costUSD float64, costSource string) *float64 {
	if costSource == "" || costSource == types.CostSourceUnknown {
		return nil
	}
	return &costUSD
}

// eventPayload is one event still to be encoded: its type and its payload.
type eventPayload struct {
	eventType string
	payload   any
}

// eventsOf encodes the payloads, in order, into events of the run.
func eventsOf(runID string, payloads []eventPayload) ([]types.Event, error) {
	events := []types.Event{}
	for _, payload := range payloads {
		event, err := eventadapters.NewEvent(runID, payload.eventType, payload.payload)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

// errorCodeOf returns the error's machine-readable code, or "sidecar_error" when it has none.
func errorCodeOf(err error) string {
	var errorCoder types.ErrorCoder
	if errors.As(err, &errorCoder) {
		return errorCoder.ErrorCode()
	}
	return unknownErrorCode
}

// What the host may send on its own: agent.event notifications and gate.decide_tool_call requests.
// Both handlers run on the sidecar's reader goroutine. They hold stateMutex while they look at a run and
// while they emit to its sink, so the events of one run never overlap (R23). They never take startMutex.

// handlers returns the adapter's own handlers, given to the sidecar when it starts.
func (adapter *sidecarCoreAdapter) handlers() types.Handlers {
	return types.Handlers{OnNotification: adapter.handleNotification, OnRequest: adapter.handleRequest}
}

// handleNotification forwards one host event to its run's sink, or drops or rejects it (R10 to R13).
func (adapter *sidecarCoreAdapter) handleNotification(method string, params json.RawMessage) {
	// 1. Only agent.event notifications that can be read are looked at; anything else is dropped (R11).
	if method != notificationAgentEvent {
		return
	}
	var eventParams agentEventParams
	if err := json.Unmarshal(params, &eventParams); err != nil {
		return
	}

	// 2. Find the run. An unknown run, or one whose sink already failed, gets nothing (R11, R17).
	adapter.stateMutex.Lock()
	defer adapter.stateMutex.Unlock()
	run := adapter.activeRuns[eventParams.RunID]
	if run == nil || run.sinkError != nil {
		return
	}

	// 3. The host's own gate_decision is dropped: Forge records the decision it made itself (R13).
	if eventParams.Event.Type == eventadapters.EventTypeGateDecision {
		return
	}

	// 4. Forward the event, or emit one rejection error instead (R10, R12).
	event, err := hostEventFor(run.runID, run.eventRunID, eventParams.Event)
	if err != nil {
		stopRunAfterSinkFailure(run, err)
		return
	}
	// A failed emit has already stopped the run, so there is nothing more to do with the error here.
	if emitForRun(run, event) != nil {
		return
	}
	// 5. Feed the run's tool budget, so repeats, failed inputs and usefulness use the real result text.
	notices := observeBudgetEvent(run.budget, eventParams.Event)
	_ = emitToolLimitNotices(run, notices)
}

// handleRequest answers one sidecar request. Only gate.decide_tool_call is answered; it never returns an error.
func (adapter *sidecarCoreAdapter) handleRequest(method string, params json.RawMessage) (any, error) {
	if method == requestToolCall {
		return adapter.handleToolCall(params)
	}
	if method != requestGateDecideToolCall {
		return nil, sharederrors.NewErrInvalidInput(methodField, fmt.Sprintf("%q %s", method, unknownRequestReason))
	}
	return adapter.handleGateRequest(params), nil
}

// toolCallParams are the params of a tool.call request from the sidecar's read_page or search_web handler.
type toolCallParams struct {
	RunID     string          `json:"run_id"`
	ToolName  string          `json:"tool_name"`
	InputJSON json.RawMessage `json:"input_json"`
}

// toolCallAnswer is the text a Forge tool sends back to the model.
type toolCallAnswer struct {
	Text    string `json:"text"`
	IsError bool   `json:"is_error,omitempty"`
}

// handleToolCall runs one of Forge's own tools (read_page, search_web) for an active run. It requires the
// gate to have allowed exactly this tool and input for the active run (the gate already counted the budget),
// consumes that authorization once, and uses the live run context so abort or cancel reaches the tool.
func (adapter *sidecarCoreAdapter) handleToolCall(params json.RawMessage) (any, error) {
	var callParams toolCallParams
	if err := json.Unmarshal(params, &callParams); err != nil {
		return nil, sharederrors.NewErrInvalidInput("tool_call", "the tool call request could not be read")
	}
	toolName := normalizeForgeToolName(callParams.ToolName)
	input := callParams.InputJSON
	if isMissingJSON(input) {
		input = json.RawMessage("{}")
	}
	executor, callContext, err := adapter.takeToolAuthorization(callParams, toolName, input)
	if err != nil {
		return nil, err
	}
	if callContext == nil {
		callContext = context.Background()
	}
	if err := callContext.Err(); err != nil {
		// A failed tool call is a tool result for the model, not a JSON-RPC error.
		return toolCallAnswer{Text: err.Error(), IsError: true}, nil //nolint:nilerr // tool failures are returned as is_error answers
	}
	text, err := executor(callContext, toolName, input)
	if err != nil {
		// A failed tool call is a tool result for the model, not a JSON-RPC error.
		return toolCallAnswer{Text: err.Error(), IsError: true}, nil //nolint:nilerr // tool failures are returned as is_error answers
	}
	return toolCallAnswer{Text: text}, nil
}

// takeToolAuthorization consumes the gate authorization of one tool call and returns its executor and run context.
func (adapter *sidecarCoreAdapter) takeToolAuthorization(callParams toolCallParams, toolName string, input json.RawMessage) (types.AgentToolExecutor, context.Context, error) {
	authKey := toolCallAuthKey(toolName, input)
	adapter.stateMutex.Lock()
	defer adapter.stateMutex.Unlock()
	run := adapter.activeRuns[callParams.RunID]
	if run == nil || run.sinkError != nil {
		return nil, nil, sharederrors.NewErrInvalidInput("run_id", "the tool call run is not active")
	}
	if !slices.Contains(run.allowedTools, toolName) || run.toolExecutor == nil {
		return nil, nil, sharederrors.NewErrInvalidInput("tool_name", fmt.Sprintf("%s is not available for this run", toolName))
	}
	if run.toolAuth[authKey] <= 0 {
		return nil, nil, sharederrors.NewErrInvalidInput("tool_name", fmt.Sprintf("%s call was not allowed by the gate", toolName))
	}
	run.toolAuth[authKey]--
	return run.toolExecutor, run.callContext, nil
}

// toolCallAuthKey identifies one gate-allowed product tool call by tool and canonical input JSON.
func toolCallAuthKey(toolName string, inputJSON json.RawMessage) string {
	var value any
	if err := json.Unmarshal(inputJSON, &value); err == nil {
		if encoded, err := json.Marshal(value); err == nil {
			return toolName + "|" + string(encoded)
		}
	}
	return toolName + "|" + strings.TrimSpace(string(inputJSON))
}

// authorizeToolCall records one gate allow for a Forge product tool call of this run.
func (run *activeRun) authorizeToolCall(toolName string, inputJSON json.RawMessage) {
	if toolName != "read_page" && toolName != "search_web" {
		return
	}
	run.toolAuth[toolCallAuthKey(toolName, inputJSON)]++
}

// normalizeForgeToolName maps the SDK's MCP tool name mcp__forge__read_page back to read_page.
func normalizeForgeToolName(toolName string) string {
	if base, found := strings.CutPrefix(toolName, forgeMCPToolPrefix); found && base != "" {
		return base
	}
	return toolName
}

// handleGateRequest answers one tool call the agent wants to make (R14 to R16). Every problem is a deny.
func (adapter *sidecarCoreAdapter) handleGateRequest(params json.RawMessage) sharedmodels.ToolCallDecision {
	// 1. A request that cannot be read is denied.
	var gateParams gateRequestParams
	if err := json.Unmarshal(params, &gateParams); err != nil {
		return denyDecision(sharedmodels.RuleInvalidRequest, unreadableGateRequestReason)
	}
	gateParams.ToolName = normalizeForgeToolName(gateParams.ToolName)

	// 2. A request for a run that is not active is denied. Nothing is recorded: there is no run to record it in.
	adapter.stateMutex.Lock()
	defer adapter.stateMutex.Unlock()
	run := adapter.activeRuns[gateParams.RunID]
	if run == nil {
		return denyDecision(sharedmodels.RuleInvalidRequest, inactiveRunGateReason)
	}
	if run.sinkError != nil {
		return denyDecision(sharedmodels.RuleInvalidRequest, decisionNotRecordedReason)
	}

	// 3. Decide, using the run's own phase and profile, and feed the run's tool budget.
	decision, notices := adapter.decideForRun(run, gateParams)
	if decision.Allow && !decision.Capture {
		run.authorizeToolCall(gateParams.ToolName, gateParams.InputJSON)
	}

	// 4. Record the decision before answering. A decision that cannot be recorded becomes a deny, and the run stops.
	if err := emitGateDecision(run, gateParams.ToolName, decision); err != nil {
		return denyDecision(sharedmodels.RuleInvalidRequest, decisionNotRecordedReason)
	}
	if err := emitToolLimitNotices(run, notices); err != nil {
		return denyDecision(sharedmodels.RuleInvalidRequest, decisionNotRecordedReason)
	}
	return decision
}

// decideForRun checks the request against the run, then asks the decider (R14, R15).
// A capture never allows the tool to run. The run's tool budget is asked before an allowed call starts.
func (adapter *sidecarCoreAdapter) decideForRun(run *activeRun, gateParams gateRequestParams) (sharedmodels.ToolCallDecision, []types.ToolLimitData) {
	if problem := gateRequestProblem(run, gateParams); problem != "" {
		return denyDecision(sharedmodels.RuleInvalidRequest, problem), nil
	}
	// The SDK hands back a run's output schema answer by calling its own StructuredOutput tool. The tool only
	// records JSON, so a run that asked for structured output may always use it. It is not a task tool call.
	if run.wantsStructuredOutput && gateParams.ToolName == structuredOutputToolName {
		return sharedmodels.ToolCallDecision{Allow: true, Capture: false, Rule: sharedmodels.RuleStructuredOutput, Reason: structuredOutputReason}, nil
	}
	if !slices.Contains(run.allowedTools, gateParams.ToolName) {
		return denyDecision(sharedmodels.RuleToolNotAllowed, fmt.Sprintf(toolNotAllowedReasonTemplate, gateParams.ToolName)), nil
	}
	if adapter.decider == nil {
		return denyDecision(sharedmodels.RuleGateMisconfigured, gateMisconfiguredReason), nil
	}
	decision := adapter.decider.DecideToolCall(sharedmodels.ToolCallRequest{
		Phase:         run.phase,
		ProfileName:   run.profileName,
		ToolName:      gateParams.ToolName,
		InputJSON:     gateParams.InputJSON,
		TargetPath:    gateParams.TargetPath,
		EffectClass:   gateParams.EffectClass,
		ReadAllowlist: run.readAllowlist,
	})
	if decision.Capture {
		decision.Allow = false
	}
	return applyToolBudget(run, gateParams, decision)
}

// applyToolBudget notes a gate refusal and asks the budget before an allowed call starts.
func applyToolBudget(run *activeRun, gateParams gateRequestParams, decision sharedmodels.ToolCallDecision) (sharedmodels.ToolCallDecision, []types.ToolLimitData) {
	if run.budget == nil {
		return decision, nil
	}
	if !decision.Allow {
		return decision, run.budget.RecordRefusal(gateParams.ToolName)
	}
	budgetDecision, notices := run.budget.CheckToolCall(gateParams.ToolName, gateParams.InputJSON)
	if !budgetDecision.Allow {
		return budgetDecision, notices
	}
	if budgetDecision.Reason != "" {
		if decision.Reason == "" {
			decision.Reason = budgetDecision.Reason
		} else {
			decision.Reason += " " + budgetDecision.Reason
		}
	}
	return decision, notices
}

// observeBudgetEvent feeds one host tool_call or tool_result event into the run's budget.
func observeBudgetEvent(budget types.ToolCallBudget, event agentWireEvent) []types.ToolLimitData {
	if budget == nil {
		return nil
	}
	switch event.Type {
	case eventadapters.EventTypeToolCall:
		var data types.ToolCallData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			return nil
		}
		budget.ObserveToolCall(data.ToolUseID, normalizeForgeToolName(data.ToolName), data.Input)
	case eventadapters.EventTypeToolResult:
		var data types.ToolResultData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			return nil
		}
		return budget.ObserveToolResult(data.ToolUseID, data.IsError, data.Text)
	}
	return nil
}

// emitToolLimitNotices records one tool_limit event for each notice. The caller holds stateMutex.
func emitToolLimitNotices(run *activeRun, notices []types.ToolLimitData) error {
	for _, notice := range notices {
		event, err := eventadapters.NewEvent(run.eventRunID, eventadapters.EventTypeToolLimit, notice)
		if err != nil {
			stopRunAfterSinkFailure(run, err)
			return err
		}
		if err := emitForRun(run, event); err != nil {
			return err
		}
	}
	return nil
}

// denyDecision is a deny with a rule and a reason. It never captures.
func denyDecision(rule string, reason string) sharedmodels.ToolCallDecision {
	return sharedmodels.ToolCallDecision{Allow: false, Capture: false, Rule: rule, Reason: reason}
}

// emitGateDecision records the answer as one gate_decision event. The tool input is never put in the event.
// The caller holds stateMutex.
func emitGateDecision(run *activeRun, toolName string, decision sharedmodels.ToolCallDecision) error {
	event, err := eventadapters.NewEvent(run.eventRunID, eventadapters.EventTypeGateDecision, types.GateDecisionData{
		ToolName: toolName, Decision: gateDecisionWord(decision), Reason: decision.Reason,
	})
	if err != nil {
		stopRunAfterSinkFailure(run, err)
		return err
	}
	return emitForRun(run, event)
}

// gateDecisionWord is capture, allow or deny.
func gateDecisionWord(decision sharedmodels.ToolCallDecision) string {
	if decision.Capture {
		return gateDecisionCapture
	}
	if decision.Allow {
		return gateDecisionAllow
	}
	return gateDecisionDeny
}

// EventRunIDOf is the run id the events of a request are saved under: its EventRunID, or its RunID when blank.
func EventRunIDOf(request types.AgentRunRequest) string {
	if request.EventRunID != "" {
		return request.EventRunID
	}
	return request.RunID
}

// hostEventFor returns the host event to forward, or the rejection error event that replaces it (R10, R12).
// Missing or null data is forwarded as {}. The run id (the sidecar's runID is only matched, events carry eventRunID) and a zero At come from Forge, not the host.
func hostEventFor(runID string, eventRunID string, wireEvent agentWireEvent) (types.Event, error) {
	problem := hostEventProblem(runID, wireEvent)
	if problem != "" {
		message := fmt.Sprintf(rejectedEventMessageTemplate, firstRunes(wireEvent.Type, maxRejectedTypeRunes), problem)
		return eventadapters.NewEvent(eventRunID, eventadapters.EventTypeError, types.ErrorData{Message: message, Code: SidecarEventRejectedCode})
	}
	data := wireEvent.Data
	if isMissingJSON(data) {
		data = json.RawMessage("{}")
	}
	return types.Event{RunID: eventRunID, Type: wireEvent.Type, Data: data}, nil
}

// firstRunes cuts text to at most limit runes, so a long host value never floods the event log.
func firstRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// emitForRun sends one event to the run's sink. On failure it stops the run (R17). The caller holds stateMutex.
func emitForRun(run *activeRun, event types.Event) error {
	if err := run.sink.Emit(event); err != nil {
		stopRunAfterSinkFailure(run, err)
		return err
	}
	return nil
}

// stopRunAfterSinkFailure keeps the first failure and cancels the pending agent.run call. The caller holds stateMutex.
func stopRunAfterSinkFailure(run *activeRun, err error) {
	if run.sinkError == nil {
		run.sinkError = err
	}
	run.cancelCall()
}
