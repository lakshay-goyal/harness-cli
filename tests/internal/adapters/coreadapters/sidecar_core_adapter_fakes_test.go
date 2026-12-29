package coreadapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/sidecar"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Wire names the fake host understands (S09 §4.2).
const (
	sidecarCoreMethodAgentRun       = "agent.run"
	sidecarCoreMethodAgentFork      = "agent.fork"
	sidecarCoreMethodAgentAbort     = "agent.abort"
	sidecarCoreNotificationEvent    = "agent.event"
	sidecarCoreRequestGateDecide    = "gate.decide_tool_call"
	sidecarCoreDefaultAbortResult   = `{"aborted":true}`
	sidecarCoreTestRunID            = "run-20261128T090000-a1b2c3"
	sidecarCoreFailedSessionPrefix  = "sidecar-failed-"
	sidecarCoreDefaultResultJSON    = `{"session_id":"sess-1","final_text":"done","usage":{"model":"claude-opus-5-5","input_tokens":100,"output_tokens":40,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.25},"stop_reason":"completed"}`
	sidecarCoreDefaultWorkDirectory = "/work/demo"
)

// sidecarCoreAllCapabilities is what a complete agent host announces.
var sidecarCoreAllCapabilities = []string{sidecarCoreMethodAgentRun, sidecarCoreMethodAgentAbort, sidecarCoreMethodAgentFork}

// sidecarCoreFakeStep is one thing the fake host does while agent.run is pending, in order.
type sidecarCoreFakeStep struct {
	notificationMethod string // "" means agent.event
	notificationParams string // when set, sent through OnNotification
	requestMethod      string // "" means gate.decide_tool_call
	requestParams      string // when set, sent through OnRequest; the answer is kept
	action             func() // when set, run as is (cancel the caller, call Run again, Close …)
	waitForCallDone    bool   // when true, wait until the agent.run call's context ends
}

// sidecarCoreFakeRunScript is how the fake host answers one agent.run.
type sidecarCoreFakeRunScript struct {
	steps      []sidecarCoreFakeStep
	resultJSON string // decoded into the caller's result when err is nil
	err        error
}

// sidecarCoreFakeCall is one Call the adapter made on the fake client.
type sidecarCoreFakeCall struct {
	method      string
	paramsJSON  string
	contextErr  error // the call context's error when the call was made
	hasDeadline bool
	deadline    time.Time
}

// sidecarCoreFakeAnswer is what the adapter answered to one sidecar request.
type sidecarCoreFakeAnswer struct {
	method string
	answer any
	err    error
}

// sidecarCoreFakeClient is a sidecar.Client that plays scripted host behaviour synchronously from inside Call,
// calling the captured handlers the way S09's reader goroutine would (spec D17).
type sidecarCoreFakeClient struct {
	mutex            sync.Mutex
	handlers         types.Handlers
	capabilities     []string
	runScripts       map[string]sidecarCoreFakeRunScript // by run id
	defaultRunScript sidecarCoreFakeRunScript            // used when the run id has no script
	forkResultJSON   string
	forkError        error
	abortResultJSON  string // "" means {"aborted":true}
	abortError       error
	closeError       error
	closeCount       int
	customTools      bool
	closed           bool
	broken           bool // the fake process is gone, as Broken of the real client reports
	calls            []sidecarCoreFakeCall
	answers          []sidecarCoreFakeAnswer
}

// newSidecarCoreFakeClient returns a fake host with every capability that completes every run.
func newSidecarCoreFakeClient() *sidecarCoreFakeClient {
	return &sidecarCoreFakeClient{
		capabilities:     sidecarCoreAllCapabilities,
		runScripts:       map[string]sidecarCoreFakeRunScript{},
		defaultRunScript: sidecarCoreFakeRunScript{resultJSON: sidecarCoreDefaultResultJSON},
	}
}

// Call records the call and plays agent.run, agent.fork or agent.abort.
func (client *sidecarCoreFakeClient) Call(ctx context.Context, method string, params any, result any) error {
	client.recordCall(ctx, method, params)
	switch method {
	case sidecarCoreMethodAgentRun:
		return client.playRun(ctx, params, result)
	case sidecarCoreMethodAgentFork:
		return sidecarCoreDecodeOrFail(client.forkError, client.forkResultJSON, result)
	case sidecarCoreMethodAgentAbort:
		return sidecarCoreDecodeOrFail(client.abortError, client.abortResult(), result)
	}
	return sharederrors.NewErrCapabilityNotSupported(sidecar.LanguageTypeScript, method)
}

// Capabilities returns the announced methods.
func (client *sidecarCoreFakeClient) Capabilities() []string {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	return append([]string{}, client.capabilities...)
}

// Hello returns a TypeScript hello answer with the announced methods.
func (client *sidecarCoreFakeClient) Hello() types.HelloResult {
	return types.HelloResult{ProtocolVersion: sidecar.ProtocolVersion, Language: sidecar.LanguageTypeScript,
		Capabilities: client.Capabilities(), CustomTools: client.customTools}
}

// Broken reports what breakProcess set.
func (client *sidecarCoreFakeClient) Broken() bool {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	return client.broken
}

// breakProcess makes the fake a client whose process crashed.
func (client *sidecarCoreFakeClient) breakProcess() {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	client.broken = true
}

// Close counts the call, marks the fake closed and returns closeError.
func (client *sidecarCoreFakeClient) Close(ctx context.Context) error {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	client.closeCount++
	client.closed = true
	return client.closeError
}

// setHandlers keeps the handlers the adapter gave the starter.
func (client *sidecarCoreFakeClient) setHandlers(handlers types.Handlers) {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	client.handlers = handlers
}

// setRunScript sets how the fake answers agent.run for one run id.
func (client *sidecarCoreFakeClient) setRunScript(runID string, script sidecarCoreFakeRunScript) {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	client.runScripts[runID] = script
}

// recordCall keeps the method, the encoded params and the call context's state.
func (client *sidecarCoreFakeClient) recordCall(ctx context.Context, method string, params any) {
	encodedParams, err := json.Marshal(params)
	if err != nil {
		encodedParams = []byte("could not encode params: " + err.Error())
	}
	deadline, hasDeadline := ctx.Deadline()
	call := sidecarCoreFakeCall{method: method, paramsJSON: string(encodedParams), contextErr: ctx.Err(), hasDeadline: hasDeadline, deadline: deadline}

	client.mutex.Lock()
	defer client.mutex.Unlock()
	client.calls = append(client.calls, call)
}

// playRun plays the run's steps, then answers like S09: cancelled, timed out, closed, the script's error or its result.
func (client *sidecarCoreFakeClient) playRun(ctx context.Context, params any, result any) error {
	script := client.scriptFor(sidecarCoreRunIDOf(params))
	for _, step := range script.steps {
		client.playStep(ctx, step)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return sharederrors.NewErrSidecarCallTimedOut(sidecarCoreMethodAgentRun, ctx.Err())
	}
	if ctx.Err() != nil {
		return sharederrors.NewErrSidecarCallCancelled(sidecarCoreMethodAgentRun, ctx.Err())
	}
	if client.isClosed() && !client.Broken() { // like the real client: a crash stays the reason after Close
		return sharederrors.NewErrSidecarClosed(sidecar.LanguageTypeScript)
	}
	return sidecarCoreDecodeOrFail(script.err, script.resultJSON, result)
}

// playStep does one step, calling the handlers without holding the fake's mutex.
func (client *sidecarCoreFakeClient) playStep(ctx context.Context, step sidecarCoreFakeStep) {
	handlers := client.currentHandlers()
	if step.notificationParams != "" && handlers.OnNotification != nil {
		handlers.OnNotification(sidecarCoreOrDefault(step.notificationMethod, sidecarCoreNotificationEvent), json.RawMessage(step.notificationParams))
	}
	if step.requestParams != "" && handlers.OnRequest != nil {
		method := sidecarCoreOrDefault(step.requestMethod, sidecarCoreRequestGateDecide)
		answer, err := handlers.OnRequest(method, json.RawMessage(step.requestParams))
		client.recordAnswer(sidecarCoreFakeAnswer{method: method, answer: answer, err: err})
	}
	if step.action != nil {
		step.action()
	}
	if step.waitForCallDone {
		<-ctx.Done()
	}
}

// scriptFor returns the run's own script, or the default one.
func (client *sidecarCoreFakeClient) scriptFor(runID string) sidecarCoreFakeRunScript {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	script, found := client.runScripts[runID]
	if !found {
		return client.defaultRunScript
	}
	return script
}

func (client *sidecarCoreFakeClient) currentHandlers() types.Handlers {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	return client.handlers
}

func (client *sidecarCoreFakeClient) isClosed() bool {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	return client.closed
}

func (client *sidecarCoreFakeClient) abortResult() string {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	return sidecarCoreOrDefault(client.abortResultJSON, sidecarCoreDefaultAbortResult)
}

func (client *sidecarCoreFakeClient) recordAnswer(answer sidecarCoreFakeAnswer) {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	client.answers = append(client.answers, answer)
}

// callsTo returns every call made with one method, in order.
func (client *sidecarCoreFakeClient) callsTo(method string) []sidecarCoreFakeCall {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	matchingCalls := []sidecarCoreFakeCall{}
	for _, call := range client.calls {
		if call.method == method {
			matchingCalls = append(matchingCalls, call)
		}
	}
	return matchingCalls
}

// recordedAnswers returns every answer the adapter gave to a sidecar request, in order.
func (client *sidecarCoreFakeClient) recordedAnswers() []sidecarCoreFakeAnswer {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	return append([]sidecarCoreFakeAnswer{}, client.answers...)
}

func (client *sidecarCoreFakeClient) closeCalls() int {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	return client.closeCount
}

// sidecarCoreFakeStarter hands out one fake client and keeps the handlers and the context it was given.
// startErrors[i] (when not nil) is returned by start number i+1 instead of the client.
type sidecarCoreFakeStarter struct {
	mutex        sync.Mutex
	client       *sidecarCoreFakeClient
	laterClients []*sidecarCoreFakeClient // the clients of start 2, 3 …; when there is none, client is handed out again
	startErrors  []error
	startAction  func() // when set, called inside every start, before it answers
	startCount   int
	handlers     types.Handlers
	startContext context.Context // the context of the last start
}

// Language returns typescript.
func (starter *sidecarCoreFakeStarter) Language() string { return sidecar.LanguageTypeScript }

// StartSidecar counts the start, keeps the handlers and the context, and returns the client or the scripted error.
func (starter *sidecarCoreFakeStarter) StartSidecar(ctx context.Context, handlers types.Handlers) (types.Client, error) {
	starter.mutex.Lock()
	starter.startCount++
	startIndex := starter.startCount - 1
	starter.handlers = handlers
	starter.startContext = ctx
	startAction := starter.startAction
	starter.mutex.Unlock()

	if startAction != nil {
		startAction()
	}

	if startIndex < len(starter.startErrors) && starter.startErrors[startIndex] != nil {
		return nil, starter.startErrors[startIndex]
	}
	client := starter.client
	if startIndex > 0 && startIndex <= len(starter.laterClients) {
		client = starter.laterClients[startIndex-1]
	}
	client.setHandlers(handlers)
	return client, nil
}

func (starter *sidecarCoreFakeStarter) startCalls() int {
	starter.mutex.Lock()
	defer starter.mutex.Unlock()
	return starter.startCount
}

func (starter *sidecarCoreFakeStarter) capturedHandlers() types.Handlers {
	starter.mutex.Lock()
	defer starter.mutex.Unlock()
	return starter.handlers
}

// capturedStartContext returns the context the last start was given, or nil when nothing started.
func (starter *sidecarCoreFakeStarter) capturedStartContext() context.Context {
	starter.mutex.Lock()
	defer starter.mutex.Unlock()
	return starter.startContext
}

// requireHandlers returns the captured handlers and stops the test when the adapter gave none.
func (starter *sidecarCoreFakeStarter) requireHandlers(t *testing.T) types.Handlers {
	t.Helper()
	handlers := starter.capturedHandlers()
	if handlers.OnNotification == nil || handlers.OnRequest == nil {
		t.Fatalf("expected the adapter to start the sidecar with both handlers set")
	}
	return handlers
}

// sidecarCoreRecordingDecider keeps every request and answers decisions in order (the last one repeats).
// With no decisions it allows.
type sidecarCoreRecordingDecider struct {
	mutex     sync.Mutex
	decisions []sharedmodels.ToolCallDecision
	requests  []sharedmodels.ToolCallRequest
}

// DecideToolCall records the request and returns the next decision.
func (decider *sidecarCoreRecordingDecider) DecideToolCall(request sharedmodels.ToolCallRequest) sharedmodels.ToolCallDecision {
	decider.mutex.Lock()
	defer decider.mutex.Unlock()
	decider.requests = append(decider.requests, request)
	if len(decider.decisions) == 0 {
		return sharedmodels.ToolCallDecision{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: request.ToolName + " allowed"}
	}
	decisionIndex := len(decider.requests) - 1
	if decisionIndex >= len(decider.decisions) {
		decisionIndex = len(decider.decisions) - 1
	}
	return decider.decisions[decisionIndex]
}

func (decider *sidecarCoreRecordingDecider) recordedRequests() []sharedmodels.ToolCallRequest {
	decider.mutex.Lock()
	defer decider.mutex.Unlock()
	return append([]sharedmodels.ToolCallRequest{}, decider.requests...)
}

// sidecarCoreRecordingSink keeps every event and counts every Emit call. It is safe for concurrent use.
// When failOnCall > 0, that call (1-based) returns testutil.ErrDiskFull and the event is not kept.
type sidecarCoreRecordingSink struct {
	mutex      sync.Mutex
	events     []types.Event
	failOnCall int
	emitCalls  int
}

// Emit keeps the event, or fails on the call named by failOnCall.
func (sink *sidecarCoreRecordingSink) Emit(event types.Event) error {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	sink.emitCalls++
	if sink.failOnCall > 0 && sink.emitCalls == sink.failOnCall {
		return testutil.ErrDiskFull
	}
	sink.events = append(sink.events, event)
	return nil
}

func (sink *sidecarCoreRecordingSink) recordedEvents() []types.Event {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	return append([]types.Event{}, sink.events...)
}

func (sink *sidecarCoreRecordingSink) emitCallCount() int {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	return sink.emitCalls
}

// sidecarCoreFixture is one adapter built on a fake starter, a fake client and a recording decider.
type sidecarCoreFixture struct {
	client  *sidecarCoreFakeClient
	starter *sidecarCoreFakeStarter
	decider *sidecarCoreRecordingDecider
	adapter types.ClosableCoreAdapter
}

// newSidecarCoreFixture builds the adapter under test. Change client fields before the first Run.
func newSidecarCoreFixture() *sidecarCoreFixture {
	client := newSidecarCoreFakeClient()
	starter := &sidecarCoreFakeStarter{client: client}
	decider := &sidecarCoreRecordingDecider{}
	return &sidecarCoreFixture{client: client, starter: starter, decider: decider, adapter: coreadapters.NewSidecarCoreAdapter(starter, decider)}
}

// sidecarCoreBuilderRequest is the builder run of the spec's §4.3 example.
func sidecarCoreBuilderRequest() types.AgentRunRequest {
	return types.AgentRunRequest{
		RunID:            sidecarCoreTestRunID,
		ProfileName:      sharedmodels.ProfileBuilder,
		Prompt:           "Build node draft_post",
		Model:            testModel,
		AllowedTools:     []string{"Read", "Glob", "Grep", "Write", "Edit"},
		WriteAllowlist:   []string{"src/nodes/*/body.ts", "prompts/**"},
		MaxTurns:         60,
		TokenBudget:      300000,
		WorkingDirectory: sidecarCoreDefaultWorkDirectory,
	}
}

// sidecarCoreRequestWithID is the builder request with another run id.
func sidecarCoreRequestWithID(runID string) types.AgentRunRequest {
	request := sidecarCoreBuilderRequest()
	request.RunID = runID
	return request
}

// sidecarCoreEventParams builds agent.event params whose inner run id equals the outer one.
// An empty data leaves the data key out.
func sidecarCoreEventParams(runID string, eventType string, data string) string {
	return sidecarCoreEventParamsWithInnerID(runID, runID, eventType, data)
}

// sidecarCoreEventParamsWithInnerID builds agent.event params with separate outer and inner run ids.
func sidecarCoreEventParamsWithInnerID(outerRunID string, innerRunID string, eventType string, data string) string {
	event := map[string]json.RawMessage{
		"at":     json.RawMessage(`"2026-11-28T09:00:01Z"`),
		"run_id": sidecarCoreQuote(innerRunID),
		"type":   sidecarCoreQuote(eventType),
	}
	if data != "" {
		event["data"] = json.RawMessage(data)
	}
	params := map[string]any{"run_id": outerRunID, "event": event}
	encodedParams, err := json.Marshal(params)
	if err != nil {
		return "could not encode: " + err.Error()
	}
	return string(encodedParams)
}

// sidecarCoreNotifyStep is a step that sends one agent.event.
func sidecarCoreNotifyStep(runID string, eventType string, data string) sidecarCoreFakeStep {
	return sidecarCoreFakeStep{notificationParams: sidecarCoreEventParams(runID, eventType, data)}
}

// sidecarCoreGateParams builds gate.decide_tool_call params; an empty inputJSON leaves input_json out.
func sidecarCoreGateParams(runID string, phase string, profileName string, toolName string, inputJSON string) string {
	params := map[string]json.RawMessage{
		"run_id":       sidecarCoreQuote(runID),
		"phase":        sidecarCoreQuote(phase),
		"profile_name": sidecarCoreQuote(profileName),
		"tool_name":    sidecarCoreQuote(toolName),
	}
	if inputJSON != "" {
		params["input_json"] = json.RawMessage(inputJSON)
	}
	encodedParams, err := json.Marshal(params)
	if err != nil {
		return "could not encode: " + err.Error()
	}
	return string(encodedParams)
}

// sidecarCoreGateStep is a step that sends one gate.decide_tool_call request.
func sidecarCoreGateStep(params string) sidecarCoreFakeStep {
	return sidecarCoreFakeStep{requestParams: params}
}

// sidecarCoreDecisionOf turns a recorded gate answer into a ToolCallDecision through its JSON form.
func sidecarCoreDecisionOf(t *testing.T, answer sidecarCoreFakeAnswer) sharedmodels.ToolCallDecision {
	t.Helper()
	if answer.err != nil {
		t.Fatalf("expected a decision, never an error, got %v", answer.err)
	}
	encodedAnswer, err := json.Marshal(answer.answer)
	if err != nil {
		t.Fatalf("could not encode the answer %#v: %v", answer.answer, err)
	}
	var decision sharedmodels.ToolCallDecision
	if err := json.Unmarshal(encodedAnswer, &decision); err != nil {
		t.Fatalf("the answer %s is not a ToolCallDecision: %v", encodedAnswer, err)
	}
	return decision
}

// sidecarCoreOnlyAnswer returns the one gate answer the fake recorded.
func sidecarCoreOnlyAnswer(t *testing.T, client *sidecarCoreFakeClient) sidecarCoreFakeAnswer {
	t.Helper()
	answers := client.recordedAnswers()
	if len(answers) != 1 {
		t.Fatalf("expected exactly one answered request, got %d", len(answers))
	}
	return answers[0]
}

// sidecarCoreErrorEvents decodes the data of every error event, in order.
func sidecarCoreErrorEvents(t *testing.T, events []types.Event) []types.ErrorData {
	t.Helper()
	errorEvents := []types.ErrorData{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeError {
			continue
		}
		var errorData types.ErrorData
		decodeEventData(t, event, &errorData)
		errorEvents = append(errorEvents, errorData)
	}
	return errorEvents
}

// sidecarCoreLastRunFinished decodes the run_finished event, which must be the last event.
func sidecarCoreLastRunFinished(t *testing.T, events []types.Event) types.RunFinishedData {
	t.Helper()
	if len(events) == 0 || events[len(events)-1].Type != eventadapters.EventTypeRunFinished {
		t.Fatalf("expected run_finished as the last event, got %v", eventTypesOf(events))
	}
	var runFinished types.RunFinishedData
	decodeEventData(t, events[len(events)-1], &runFinished)
	return runFinished
}

// sidecarCoreUsageEvent decodes the one usage event.
func sidecarCoreUsageEvent(t *testing.T, events []types.Event) types.Usage {
	t.Helper()
	for _, event := range events {
		if event.Type == eventadapters.EventTypeUsage {
			var usageData types.UsageData
			decodeEventData(t, event, &usageData)
			return usageData.Usage
		}
	}
	t.Fatalf("expected a usage event, got %v", eventTypesOf(events))
	return types.Usage{}
}

// sidecarCoreAssertInvalidInput checks err is ErrInvalidInput (exit 2) naming the field.
func sidecarCoreAssertInvalidInput(t *testing.T, err error, expectedField string) {
	t.Helper()
	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput naming %s, got %v", expectedField, err)
	}
	if invalidInputError.Field != expectedField {
		t.Errorf("expected field %q, got %q", expectedField, invalidInputError.Field)
	}
	if invalidInputError.ExitCode() != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, invalidInputError.ExitCode())
	}
}

// sidecarCoreAssertExitCode checks the error knows the expected exit code.
func sidecarCoreAssertExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()
	var exitCoder types.ExitCoder
	if !errors.As(err, &exitCoder) {
		t.Fatalf("expected an error with an exit code, got %v", err)
	}
	if exitCoder.ExitCode() != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", expectedExitCode, exitCoder.ExitCode(), err)
	}
}

// sidecarCoreRunIDOf reads run_id from encoded params.
func sidecarCoreRunIDOf(params any) string {
	encodedParams, err := json.Marshal(params)
	if err != nil {
		return ""
	}
	var runIdentifier struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(encodedParams, &runIdentifier); err != nil {
		return ""
	}
	return runIdentifier.RunID
}

// sidecarCoreDecodeOrFail returns failure when set, else decodes resultJSON into result.
func sidecarCoreDecodeOrFail(failure error, resultJSON string, result any) error {
	if failure != nil {
		return failure
	}
	if result == nil || strings.TrimSpace(resultJSON) == "" {
		return nil
	}
	return json.Unmarshal([]byte(resultJSON), result)
}

func sidecarCoreOrDefault(value string, defaultValue string) string {
	if value == "" {
		return defaultValue
	}
	return value
}

func sidecarCoreQuote(text string) json.RawMessage {
	encodedText, err := json.Marshal(text)
	if err != nil {
		return json.RawMessage(`""`)
	}
	return encodedText
}
