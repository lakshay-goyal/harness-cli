package coreadapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/sidecar"
	"harness_cli/internal/testutil"
)

// sidecarCoreExpectedRunParams is the §4.3 example agent.run params, byte for byte.
const sidecarCoreExpectedRunParams = `{"run_id":"run-20261128T090000-a1b2c3","phase":"build","profile_name":"builder","prompt":"Build node draft_post","model":"anthropic/claude-opus-5.5","allowed_tools":["Read","Glob","Grep","Write","Edit"],"write_allowlist":["src/nodes/*/body.ts","prompts/**"],"max_turns":60,"token_budget":300000,"working_directory":"/work/demo"}`

// sidecarCoreAbortCallLimit is the abort call's own timeout (spec D08, abortCallTimeout).
const sidecarCoreAbortCallLimit = 5 * time.Second

// sidecarCoreClosingEvents are the events of a run that ended with a valid result.
var sidecarCoreClosingEvents = []string{"run_started", "usage", "run_finished"}

// sidecarCoreFailedRunEvents are the events of a run that ended without a result and with an error event.
var sidecarCoreFailedRunEvents = []string{"run_started", "error", "usage", "run_finished"}

// sidecarCoreResultJSON builds an agent.run wire result with a session id, a stop reason and the default usage.
func sidecarCoreResultJSON(sessionID string, stopReason string) string {
	return `{"session_id":"` + sessionID + `","final_text":"done","usage":{"model":"claude-opus-5-5","input_tokens":100,"output_tokens":40,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.25},"stop_reason":"` + stopReason + `"}`
}

// sidecarCoreDecodeRunParams decodes the one agent.run call's params into a key map.
func sidecarCoreDecodeRunParams(t *testing.T, client *sidecarCoreFakeClient) map[string]json.RawMessage {
	t.Helper()
	runCalls := client.callsTo(sidecarCoreMethodAgentRun)
	if len(runCalls) != 1 {
		t.Fatalf("expected one agent.run call, got %d", len(runCalls))
	}
	return decodeJSONKeys(t, []byte(runCalls[0].paramsJSON))
}

// T01 (R01, D02): building the adapter starts nothing.
func TestNewSidecarCoreAdapterDoesNotStartTheSidecar(t *testing.T) {
	starter := &sidecarCoreFakeStarter{client: newSidecarCoreFakeClient()}

	adapter := coreadapters.NewSidecarCoreAdapter(starter, testutil.AllowAllToolCallDecider{})

	if adapter == nil {
		t.Fatal("expected an adapter, got nil")
	}
	if starter.startCalls() != 0 {
		t.Errorf("expected no start before the first Run or Fork, got %d", starter.startCalls())
	}
}

// T02 (R04; spec E01–E03; finder E02, E03): a bad request is refused before anything starts or is emitted.
func TestRunWithInvalidRequestReturnsInvalidInputAndStartsNothing(t *testing.T) {
	testCases := []struct {
		name          string
		change        func(request *coreadapters.AgentRunRequest)
		useNilSink    bool
		expectedField string
	}{
		{name: "blank run id", change: func(request *coreadapters.AgentRunRequest) { request.RunID = "" }, expectedField: "run_id"},
		{name: "traversal run id", change: func(request *coreadapters.AgentRunRequest) { request.RunID = "../x" }, expectedField: "run_id"},
		{name: "101-character run id", change: func(request *coreadapters.AgentRunRequest) { request.RunID = strings.Repeat("r", 101) }, expectedField: "run_id"},
		{name: "unicode run id", change: func(request *coreadapters.AgentRunRequest) { request.RunID = "rün-1" }, expectedField: "run_id"},
		{name: "unknown profile", change: func(request *coreadapters.AgentRunRequest) { request.ProfileName = "admin" }, expectedField: "profile_name"},
		{name: "blank prompt", change: func(request *coreadapters.AgentRunRequest) { request.Prompt = "" }, expectedField: "prompt"},
		{name: "whitespace prompt", change: func(request *coreadapters.AgentRunRequest) { request.Prompt = " \n\t\n" }, expectedField: "prompt"},
		{name: "blank model", change: func(request *coreadapters.AgentRunRequest) { request.Model = "  " }, expectedField: "model"},
		{name: "blank working directory", change: func(request *coreadapters.AgentRunRequest) { request.WorkingDirectory = "" }, expectedField: "working_directory"},
		{name: "relative working directory", change: func(request *coreadapters.AgentRunRequest) { request.WorkingDirectory = "rel/dir" }, expectedField: "working_directory"},
		{name: "nil sink", change: func(request *coreadapters.AgentRunRequest) {}, useNilSink: true, expectedField: "sink"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			request := sidecarCoreBuilderRequest()
			testCase.change(&request)
			recordingSink := &sidecarCoreRecordingSink{}
			var sink eventadapters.EventSink = recordingSink
			if testCase.useNilSink {
				sink = nil
			}

			_, err := fixture.adapter.Run(context.Background(), request, sink)

			sidecarCoreAssertInvalidInput(t, err, testCase.expectedField)
			if fixture.starter.startCalls() != 0 {
				t.Errorf("expected no start, got %d", fixture.starter.startCalls())
			}
			if recordingSink.emitCallCount() != 0 {
				t.Errorf("expected no events, got %v", eventTypesOf(recordingSink.recordedEvents()))
			}
		})
	}
}

// T03 (R05; spec E04): a context that is already done returns aborted and emits nothing.
func TestRunWithCancelledContextReturnsAbortedWithoutEvents(t *testing.T) {
	fixture := newSidecarCoreFixture()
	sink := &sidecarCoreRecordingSink{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	result, err := fixture.adapter.Run(ctx, sidecarCoreBuilderRequest(), sink)

	assertAborted(t, result, err)
	if fixture.starter.startCalls() != 0 {
		t.Errorf("expected the starter never to be called, got %d", fixture.starter.startCalls())
	}
	if sink.emitCallCount() != 0 {
		t.Errorf("expected no events, got %v", eventTypesOf(sink.recordedEvents()))
	}
}

// T04 (R02; spec E07): the sidecar starts once, with the adapter's own handlers, and is reused.
func TestRunStartsTheSidecarOnceAndReusesIt(t *testing.T) {
	fixture := newSidecarCoreFixture()

	_, firstError := fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID("run-a"), &sidecarCoreRecordingSink{})
	_, secondError := fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID("run-b"), &sidecarCoreRecordingSink{})

	if firstError != nil || secondError != nil {
		t.Fatalf("expected two successful runs, got %v and %v", firstError, secondError)
	}
	if fixture.starter.startCalls() != 1 {
		t.Errorf("expected exactly one start, got %d", fixture.starter.startCalls())
	}
	handlers := fixture.starter.capturedHandlers()
	if handlers.OnNotification == nil || handlers.OnRequest == nil {
		t.Errorf("expected both handlers to be set, got notification=%t request=%t", handlers.OnNotification != nil, handlers.OnRequest != nil)
	}
	if len(fixture.client.callsTo(sidecarCoreMethodAgentRun)) != 2 {
		t.Errorf("expected two agent.run calls on the same client, got %d", len(fixture.client.callsTo(sidecarCoreMethodAgentRun)))
	}
}

// T04 (R02; review F01): the sidecar serves every later run, so it is started with a context that does not end
// when the first caller's context ends.
func TestRunStartsTheSidecarWithAContextThatOutlivesTheCaller(t *testing.T) {
	fixture := newSidecarCoreFixture()
	callerContext, cancelCaller := context.WithCancel(context.Background())

	_, err := fixture.adapter.Run(callerContext, sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})
	cancelCaller()

	if err != nil {
		t.Fatalf("expected the run to succeed, got %v", err)
	}
	startContext := fixture.starter.capturedStartContext()
	if startContext == nil {
		t.Fatal("expected the sidecar to be started with a context")
	}
	if startContext.Err() != nil {
		t.Errorf("expected the start context to outlive the cancelled caller, got %v", startContext.Err())
	}
}

// T05 (R02; spec E05; finder E09, E11): a start failure is returned unchanged, nothing is kept, and the next Run starts again.
func TestRunReturnsStarterErrorAndRetriesOnNextCall(t *testing.T) {
	fixture := newSidecarCoreFixture()
	startError := sharederrors.NewErrSidecarUnavailable(sidecar.LanguageTypeScript, "could not start node", nil)
	fixture.starter.startErrors = []error{startError}
	firstSink := &sidecarCoreRecordingSink{}

	_, firstError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), firstSink)
	secondResult, secondError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

	if !errors.Is(firstError, startError) {
		t.Errorf("expected the starter's error unchanged, got %v", firstError)
	}
	sidecarCoreAssertExitCode(t, firstError, sharederrors.ExitCodeDependencyUnavailable)
	if firstSink.emitCallCount() != 0 {
		t.Errorf("expected no events for a failed start, got %v", eventTypesOf(firstSink.recordedEvents()))
	}
	if secondError != nil || secondResult.SessionID != "sess-1" {
		t.Errorf("expected the second Run to start again and succeed, got %+v, %v", secondResult, secondError)
	}
	if fixture.starter.startCalls() != 2 {
		t.Errorf("expected the starter to be called again, got %d calls", fixture.starter.startCalls())
	}
}

// T06 (R03, D16; spec E06; finder E13, E14): a host without agent.run or agent.abort is closed and refused.
func TestRunRefusesSidecarWithoutAgentAbort(t *testing.T) {
	testCases := []struct {
		name               string
		capabilities       []string
		closeError         error
		expectedCapability string
	}{
		{name: "only agent.run", capabilities: []string{"agent.run"}, expectedCapability: "agent.abort"},
		{name: "no capabilities names agent.run first", capabilities: []string{}, expectedCapability: "agent.run"},
		{name: "only agent.abort", capabilities: []string{"agent.abort", "agent.fork"}, expectedCapability: "agent.run"},
		{name: "close fails too", capabilities: []string{"agent.run"}, closeError: errors.New("kill failed"), expectedCapability: "agent.abort"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.capabilities = testCase.capabilities
			fixture.client.closeError = testCase.closeError
			sink := &sidecarCoreRecordingSink{}

			_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

			var capabilityError *sharederrors.ErrCapabilityNotSupported
			if !errors.As(err, &capabilityError) {
				t.Fatalf("expected ErrCapabilityNotSupported, got %v", err)
			}
			if capabilityError.Capability != testCase.expectedCapability {
				t.Errorf("expected %s to be named, got %q", testCase.expectedCapability, capabilityError.Capability)
			}
			sidecarCoreAssertExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
			if fixture.client.closeCalls() != 1 {
				t.Errorf("expected the client to be closed once, got %d", fixture.client.closeCalls())
			}
			if len(fixture.client.callsTo(sidecarCoreMethodAgentRun)) != 0 || sink.emitCallCount() != 0 {
				t.Errorf("expected no agent.run and no events, got %d calls and %v", len(fixture.client.callsTo(sidecarCoreMethodAgentRun)), eventTypesOf(sink.recordedEvents()))
			}
		})
	}
}

// ADR 0008: the sidecar reports usage under the OpenRouter id it was sent; the result gives back the Forge id, so the
// price table still finds it. Any other reported model is kept as it is.
func TestRunReportsUsageUnderTheForgeModelId(t *testing.T) {
	testCases := []struct {
		name          string
		reportedModel string
		expectedModel string
	}{
		{name: "OpenRouter id of the request", reportedModel: "anthropic/claude-opus-5.5", expectedModel: testModel},
		{name: "Forge id", reportedModel: testModel, expectedModel: testModel},
		{name: "a different model", reportedModel: "anthropic/claude-haiku-5.5", expectedModel: "anthropic/claude-haiku-5.5"},
		{name: "blank", reportedModel: "", expectedModel: testModel},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: `{"session_id":"sess-1","final_text":"done","usage":{"model":"` +
				testCase.reportedModel + `","input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0},"stop_reason":"completed"}`}

			result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if result.Usage.Model != testCase.expectedModel {
				t.Errorf("expected usage model %q, got %q", testCase.expectedModel, result.Usage.Model)
			}
		})
	}
}

// T07 (R07, R08): the wire params match §4.3 exactly and the result becomes usage, run_finished and the AgentRunResult.
func TestRunSendsWireParamsAndReturnsMappedResult(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: `{"session_id":"sess-1","final_text":"done","structured_output_json":{"ok":true},"usage":{"model":"claude-opus-5-5","input_tokens":100,"output_tokens":40,"cache_read_tokens":3,"cache_write_tokens":2,"cost_usd":0.25},"stop_reason":"completed"}`}
	sink := &sidecarCoreRecordingSink{}

	result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	runCalls := fixture.client.callsTo(sidecarCoreMethodAgentRun)
	if len(runCalls) != 1 || runCalls[0].paramsJSON != sidecarCoreExpectedRunParams {
		t.Errorf("expected params\n%s\ngot\n%v", sidecarCoreExpectedRunParams, runCalls)
	}
	expectedUsage := eventadapters.Usage{Model: testModel, InputTokens: 100, OutputTokens: 40, CacheReadTokens: 3, CacheWriteTokens: 2, CostUSD: 0.25}
	if result.SessionID != "sess-1" || result.FinalText != "done" || result.StopReason != coreadapters.StopReasonCompleted || result.Usage != expectedUsage || result.NumTurns != 0 {
		t.Errorf("unexpected result: %+v", result)
	}
	if compactJSON(t, result.StructuredOutputJSON) != `{"ok":true}` {
		t.Errorf("expected the structured output, got %s", result.StructuredOutputJSON)
	}

	events := sink.recordedEvents()
	assertEventTypes(t, events, sidecarCoreClosingEvents)
	if len(events) != len(sidecarCoreClosingEvents) {
		t.Fatalf("expected %d events, got %d", len(sidecarCoreClosingEvents), len(events))
	}
	for _, event := range events {
		if event.RunID != sidecarCoreTestRunID || !event.At.IsZero() {
			t.Errorf("expected run id %s and a zero At on %s, got %q and %v", sidecarCoreTestRunID, event.Type, event.RunID, event.At)
		}
	}
	var runStarted eventadapters.RunStartedData
	decodeEventData(t, events[0], &runStarted)
	if runStarted != (eventadapters.RunStartedData{ProfileName: "builder", Model: testModel}) {
		t.Errorf("unexpected run_started data: %+v", runStarted)
	}
	if sidecarCoreUsageEvent(t, events) != expectedUsage {
		t.Errorf("unexpected usage event: %+v", sidecarCoreUsageEvent(t, events))
	}
	runFinished := sidecarCoreLastRunFinished(t, events)
	if runFinished.ProfileName != "builder" || runFinished.SessionID != "sess-1" || runFinished.StopReason != coreadapters.StopReasonCompleted || runFinished.Usage != expectedUsage {
		t.Errorf("unexpected run_finished data: %+v", runFinished)
	}
}

// T08 (R07, D03, §4.4): the phase sent comes from the profile.
func TestRunSendsPhaseDerivedFromProfile(t *testing.T) {
	testCases := []struct {
		profileName   string
		expectedPhase sharedmodels.ProjectPhase
	}{
		{profileName: sharedmodels.ProfileInterviewer, expectedPhase: sharedmodels.PhaseIntake},
		{profileName: sharedmodels.ProfileResearcher, expectedPhase: sharedmodels.PhaseResearch},
		{profileName: sharedmodels.ProfileArchitect, expectedPhase: sharedmodels.PhaseDesign},
		{profileName: sharedmodels.ProfileSpecReviewer, expectedPhase: sharedmodels.PhaseDesign},
		{profileName: sharedmodels.ProfileBuilder, expectedPhase: sharedmodels.PhaseBuild},
		{profileName: sharedmodels.ProfileVerifier, expectedPhase: sharedmodels.PhaseVerify},
		{profileName: sharedmodels.ProfileJudge, expectedPhase: sharedmodels.PhaseVerify},
	}
	for _, testCase := range testCases {
		t.Run(testCase.profileName, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			request := sidecarCoreBuilderRequest()
			request.ProfileName = testCase.profileName

			_, err := fixture.adapter.Run(context.Background(), request, &sidecarCoreRecordingSink{})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			params := sidecarCoreDecodeRunParams(t, fixture.client)
			expectedPhase := `"` + string(testCase.expectedPhase) + `"`
			if string(params["phase"]) != expectedPhase || string(params["profile_name"]) != `"`+testCase.profileName+`"` {
				t.Errorf("expected phase %s for %s, got phase %s profile %s", expectedPhase, testCase.profileName, params["phase"], params["profile_name"])
			}
		})
	}
}

// T09 (R08; spec E14, E44): a blank usage model is filled and nil lists go on the wire as [].
func TestRunFillsBlankUsageModelAndSendsEmptyListsNotNull(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: `{"session_id":"sess-1","final_text":"","usage":{"model":"","input_tokens":5,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.01},"stop_reason":"completed"}`}
	request := sidecarCoreBuilderRequest()
	request.AllowedTools = nil
	request.WriteAllowlist = nil
	sink := &sidecarCoreRecordingSink{}

	result, err := fixture.adapter.Run(context.Background(), request, sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.Usage.Model != testModel {
		t.Errorf("expected the blank usage model to become %s, got %q", testModel, result.Usage.Model)
	}
	if sidecarCoreUsageEvent(t, sink.recordedEvents()).Model != testModel || sidecarCoreLastRunFinished(t, sink.recordedEvents()).Usage.Model != testModel {
		t.Errorf("expected the filled model in the usage and run_finished events")
	}
	params := sidecarCoreDecodeRunParams(t, fixture.client)
	if string(params["allowed_tools"]) != "[]" || string(params["write_allowlist"]) != "[]" {
		t.Errorf("expected [] for both lists, got allowed_tools=%s write_allowlist=%s", params["allowed_tools"], params["write_allowlist"])
	}
}

// T10 (R09, R18; spec E09–E12; finder E40): a result that breaks the rules is a protocol violation with failure closing events.
func TestRunWithInvalidWireResultReturnsProtocolViolation(t *testing.T) {
	testCases := []struct {
		name          string
		resultJSON    string
		outputSchema  string
		expectedField string
	}{
		{name: "unknown stop reason", resultJSON: sidecarCoreResultJSON("sess-1", "done"), expectedField: "stop_reason"},
		{name: "traversal session id", resultJSON: sidecarCoreResultJSON("../state", "completed"), expectedField: "session_id"},
		{name: "blank session id", resultJSON: sidecarCoreResultJSON("", "completed"), expectedField: "session_id"},
		{name: "129-character session id", resultJSON: sidecarCoreResultJSON(strings.Repeat("s", 129), "completed"), expectedField: "session_id"},
		{name: "negative cost", resultJSON: `{"session_id":"sess-1","final_text":"","usage":{"model":"m","input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":-1},"stop_reason":"completed"}`, expectedField: "usage"},
		{name: "negative input tokens", resultJSON: `{"session_id":"sess-1","final_text":"","usage":{"model":"m","input_tokens":-5,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0}, "stop_reason":"completed"}`, expectedField: "usage"},
		{name: "negative cache read tokens", resultJSON: `{"session_id":"sess-1","final_text":"","usage":{"model":"m","input_tokens":1,"output_tokens":1,"cache_read_tokens":-1,"cache_write_tokens":0,"cost_usd":0},"stop_reason":"completed"}`, expectedField: "usage"},
		{name: "negative cache write tokens", resultJSON: `{"session_id":"sess-1","final_text":"","usage":{"model":"m","input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":-1,"cost_usd":0},"stop_reason":"completed"}`, expectedField: "usage"},
		{name: "completed without structured output", resultJSON: sidecarCoreResultJSON("sess-1", "completed"), outputSchema: `{"type":"object"}`, expectedField: "structured_output_json"},
		{name: "completed with null structured output", resultJSON: `{"session_id":"sess-1","final_text":"","structured_output_json":null,"usage":{"model":"m","input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0},"stop_reason":"completed"}`, outputSchema: `{"type":"object"}`, expectedField: "structured_output_json"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: testCase.resultJSON}
			request := sidecarCoreBuilderRequest()
			if testCase.outputSchema != "" {
				request.OutputSchemaJSON = json.RawMessage(testCase.outputSchema)
			}
			sink := &sidecarCoreRecordingSink{}

			result, err := fixture.adapter.Run(context.Background(), request, sink)

			var violationError *sharederrors.ErrSidecarProtocolViolation
			if !errors.As(err, &violationError) {
				t.Fatalf("expected ErrSidecarProtocolViolation, got %v", err)
			}
			if violationError.Language != sidecar.LanguageTypeScript || !strings.Contains(err.Error(), testCase.expectedField) {
				t.Errorf("expected the typescript language and %s in %q", testCase.expectedField, err.Error())
			}
			sidecarCoreAssertExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
			if result.StopReason != coreadapters.StopReasonError {
				t.Errorf("expected stop reason error, got %q", result.StopReason)
			}
			events := sink.recordedEvents()
			assertEventTypes(t, events, sidecarCoreFailedRunEvents)
			runFinished := sidecarCoreLastRunFinished(t, events)
			if runFinished.SessionID != sidecarCoreFailedSessionPrefix+sidecarCoreTestRunID || runFinished.StopReason != coreadapters.StopReasonError {
				t.Errorf("expected run_finished with the placeholder session and stop error, got %+v", runFinished)
			}
			if len(fixture.client.callsTo(sidecarCoreMethodAgentAbort)) != 0 {
				t.Errorf("expected no abort for a protocol violation")
			}
		})
	}
}

// T11 (R09; spec E13): only a completed run needs structured output.
func TestRunAcceptsMaxTurnsResultWithoutStructuredOutput(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: sidecarCoreResultJSON("sess-1", "max_turns")}
	request := sidecarCoreBuilderRequest()
	request.OutputSchemaJSON = json.RawMessage(`{"type":"object"}`)
	sink := &sidecarCoreRecordingSink{}

	result, err := fixture.adapter.Run(context.Background(), request, sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.StopReason != coreadapters.StopReasonMaxTurns || result.SessionID != "sess-1" {
		t.Errorf("expected stop reason max_turns and session sess-1, got %+v", result)
	}
	assertEventTypes(t, sink.recordedEvents(), sidecarCoreClosingEvents)
}

// T12 (R06; spec E08): a second Run with an id that is still active is refused and emits nothing.
func TestRunWithActiveRunIdentifierReturnsInvalidInput(t *testing.T) {
	fixture := newSidecarCoreFixture()
	innerSink := &sidecarCoreRecordingSink{}
	var innerError error
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps: []sidecarCoreFakeStep{{action: func() {
			_, innerError = fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), innerSink)
		}}},
		resultJSON: sidecarCoreDefaultResultJSON,
	}
	outerSink := &sidecarCoreRecordingSink{}

	outerResult, outerError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), outerSink)

	sidecarCoreAssertInvalidInput(t, innerError, "run_id")
	if innerSink.emitCallCount() != 0 {
		t.Errorf("expected the inner Run to emit nothing, got %v", eventTypesOf(innerSink.recordedEvents()))
	}
	if outerError != nil || outerResult.SessionID != "sess-1" {
		t.Errorf("expected the outer run to finish normally, got %+v, %v", outerResult, outerError)
	}
	assertEventTypes(t, outerSink.recordedEvents(), sidecarCoreClosingEvents)
}

// T13 (R10; finder E27): the four allowed host event types are forwarded in order; missing or null data becomes {}.
func TestRunForwardsAllowedHostEventsInOrder(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps: []sidecarCoreFakeStep{
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "assistant_text", `{"text":"Reading the spec."}`),
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "tool_call", `{"tool_use_id":"t1","tool_name":"Read","input":{"file_path":"a.ts"}}`),
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "tool_result", `{"tool_use_id":"t1","is_error":false,"text":"…"}`),
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "error", `{"message":"tool failed","code":"tool_error"}`),
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "assistant_text", ""),
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "assistant_text", "null"),
		},
		resultJSON: sidecarCoreDefaultResultJSON,
	}
	sink := &sidecarCoreRecordingSink{}

	_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	events := sink.recordedEvents()
	assertEventTypes(t, events, []string{"run_started", "assistant_text", "tool_call", "tool_result", "error", "assistant_text", "assistant_text", "usage", "run_finished"})
	if len(events) != 9 {
		t.Fatalf("expected 9 events, got %d", len(events))
	}
	expectedData := []string{
		`{"text":"Reading the spec."}`,
		`{"tool_use_id":"t1","tool_name":"Read","input":{"file_path":"a.ts"}}`,
		`{"tool_use_id":"t1","is_error":false,"text":"…"}`,
		`{"message":"tool failed","code":"tool_error"}`,
		`{}`,
		`{}`,
	}
	for index, expected := range expectedData {
		event := events[index+1]
		if compactJSON(t, event.Data) != expected {
			t.Errorf("event %d (%s): expected data %s, got %s", index+1, event.Type, expected, event.Data)
		}
		if event.RunID != sidecarCoreTestRunID || !event.At.IsZero() {
			t.Errorf("event %d: expected run id %s and a zero At, got %q and %v", index+1, sidecarCoreTestRunID, event.RunID, event.At)
		}
	}
}

// T14 (R11; spec E15, E16; finder E25, E26): notifications for unknown runs, bad params, other methods or late events are dropped.
func TestNotificationsForUnknownRunsOrBadParamsAreDropped(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps: []sidecarCoreFakeStep{
			sidecarCoreNotifyStep("run-unknown", "assistant_text", `{"text":"not yours"}`),
			sidecarCoreNotifyStep("", "assistant_text", `{"text":"no run id"}`),
			{notificationParams: `"just a string"`},
			{notificationParams: `{bad json`},
			{notificationMethod: "agent.other", notificationParams: sidecarCoreEventParams(sidecarCoreTestRunID, "assistant_text", `{"text":"other method"}`)},
		},
		resultJSON: sidecarCoreDefaultResultJSON,
	}
	sink := &sidecarCoreRecordingSink{}

	_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)
	fixture.starter.requireHandlers(t).OnNotification(sidecarCoreNotificationEvent,
		json.RawMessage(sidecarCoreEventParams(sidecarCoreTestRunID, "assistant_text", `{"text":"late"}`)))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	assertEventTypes(t, sink.recordedEvents(), sidecarCoreClosingEvents)
	if sink.emitCallCount() != len(sidecarCoreClosingEvents) {
		t.Errorf("expected only the framing events, got %d emits", sink.emitCallCount())
	}
}

// T15 (R12, D06; spec E17–E19; finder E26, E28, E29): forbidden or malformed host events become one rejection error each.
func TestForbiddenOrMalformedHostEventsBecomeRejectionErrors(t *testing.T) {
	longType := strings.Repeat("é", 300)
	testCases := []struct {
		name            string
		params          string
		messageContains string
	}{
		{name: "run_finished type", params: sidecarCoreEventParams(sidecarCoreTestRunID, "run_finished", `{}`), messageContains: "run_finished"},
		{name: "usage type", params: sidecarCoreEventParams(sidecarCoreTestRunID, "usage", `{}`), messageContains: "usage"},
		{name: "question type", params: sidecarCoreEventParams(sidecarCoreTestRunID, "question", `{}`), messageContains: "question"},
		{name: "chat type", params: sidecarCoreEventParams(sidecarCoreTestRunID, "chat", `{}`), messageContains: "chat"},
		{name: "empty type", params: sidecarCoreEventParams(sidecarCoreTestRunID, "", `{}`), messageContains: `""`},
		{name: "case variant type", params: sidecarCoreEventParams(sidecarCoreTestRunID, "Assistant_Text", `{}`), messageContains: "Assistant_Text"},
		{name: "string data", params: sidecarCoreEventParams(sidecarCoreTestRunID, "assistant_text", `"text"`), messageContains: "data must be a JSON object"},
		{name: "array data", params: sidecarCoreEventParams(sidecarCoreTestRunID, "assistant_text", `[1]`), messageContains: "data must be a JSON object"},
		{name: "inner run id differs", params: sidecarCoreEventParamsWithInnerID(sidecarCoreTestRunID, "run-other", "assistant_text", `{}`), messageContains: "event run_id does not match"},
		{name: "inner run id empty", params: sidecarCoreEventParamsWithInnerID(sidecarCoreTestRunID, "", "assistant_text", `{}`), messageContains: "event run_id does not match"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{{notificationParams: testCase.params}}, resultJSON: sidecarCoreDefaultResultJSON}
			sink := &sidecarCoreRecordingSink{}

			_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			events := sink.recordedEvents()
			assertEventTypes(t, events, sidecarCoreFailedRunEvents)
			errorEvents := sidecarCoreErrorEvents(t, events)
			if len(errorEvents) != 1 || errorEvents[0].Code != coreadapters.SidecarEventRejectedCode {
				t.Fatalf("expected one %s error event, got %+v", coreadapters.SidecarEventRejectedCode, errorEvents)
			}
			if !strings.Contains(errorEvents[0].Message, testCase.messageContains) {
				t.Errorf("expected %q in the message %q", testCase.messageContains, errorEvents[0].Message)
			}
		})
	}

	t.Run("a 300-rune type is cut to 40 runes and a newline is not echoed raw", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
			steps: []sidecarCoreFakeStep{
				{notificationParams: sidecarCoreEventParams(sidecarCoreTestRunID, longType, `{}`)},
				{notificationParams: sidecarCoreEventParams(sidecarCoreTestRunID, "bad\ntype", `{}`)},
			},
			resultJSON: sidecarCoreDefaultResultJSON,
		}
		sink := &sidecarCoreRecordingSink{}

		_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		errorEvents := sidecarCoreErrorEvents(t, sink.recordedEvents())
		if len(errorEvents) != 2 {
			t.Fatalf("expected two rejection events, got %+v", errorEvents)
		}
		longMessage := errorEvents[0].Message
		if !strings.Contains(longMessage, strings.Repeat("é", 40)) || strings.Contains(longMessage, strings.Repeat("é", 41)) || !utf8.ValidString(longMessage) {
			t.Errorf("expected exactly 40 runes of the type in a valid UTF-8 message, got %q", longMessage)
		}
		if strings.Contains(errorEvents[1].Message, "\n") {
			t.Errorf("expected the newline in the type to be escaped, got %q", errorEvents[1].Message)
		}
	})
}

// partialBudgetData is the error.data of spec E20.
const sidecarCorePartialBudgetData = `{"session_id":"sess-9","final_text":"partial","usage":{"model":"claude-opus-5-5","input_tokens":900,"output_tokens":100,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.4},"stop_reason":"budget"}`

// T16 (R18, R19, D09; spec E20; finder E38): the partial result in a host error's data gives session, usage and cost.
func TestRunUsesPartialResultFromHostErrorData(t *testing.T) {
	testCases := []struct {
		name               string
		hostError          error
		expectedStopReason string
		expectedSessionID  string // "" means the placeholder in run_finished and "" in the result
		expectedCostUSD    float64
		expectErrorEvent   bool
	}{
		{name: "budget -32004", hostError: sharederrors.NewErrSidecarBudgetExceeded(sidecarCoreMethodAgentRun, "budget", json.RawMessage(sidecarCorePartialBudgetData)), expectedStopReason: coreadapters.StopReasonBudget, expectedSessionID: "sess-9", expectedCostUSD: 0.4},
		{name: "aborted -32002", hostError: sharederrors.NewErrSidecarRunAborted(sidecarCoreMethodAgentRun, "aborted", json.RawMessage(sidecarCorePartialBudgetData)), expectedStopReason: coreadapters.StopReasonAborted, expectedSessionID: "sess-9", expectedCostUSD: 0.4, expectErrorEvent: true},
		{name: "upstream -32003", hostError: sharederrors.NewErrSidecarUpstream(sidecarCoreMethodAgentRun, "overloaded", json.RawMessage(sidecarCorePartialBudgetData)), expectedStopReason: coreadapters.StopReasonError, expectedSessionID: "sess-9", expectedCostUSD: 0.4, expectErrorEvent: true},
		{name: "bad session id in data falls back", hostError: sharederrors.NewErrSidecarBudgetExceeded(sidecarCoreMethodAgentRun, "budget", json.RawMessage(`{"session_id":"../x","usage":{"model":"m","input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.4},"stop_reason":"budget"}`)), expectedStopReason: coreadapters.StopReasonBudget},
		{name: "malformed data falls back", hostError: sharederrors.NewErrSidecarBudgetExceeded(sidecarCoreMethodAgentRun, "budget", json.RawMessage(`{bad`)), expectedStopReason: coreadapters.StopReasonBudget},
		{name: "negative cost in data falls back", hostError: sharederrors.NewErrSidecarBudgetExceeded(sidecarCoreMethodAgentRun, "budget", json.RawMessage(`{"session_id":"sess-9","usage":{"model":"m","input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":-0.4},"stop_reason":"budget"}`)), expectedStopReason: coreadapters.StopReasonBudget},
		{name: "stop reason in data never wins", hostError: sharederrors.NewErrSidecarBudgetExceeded(sidecarCoreMethodAgentRun, "budget", json.RawMessage(strings.Replace(sidecarCorePartialBudgetData, `"stop_reason":"budget"`, `"stop_reason":"completed"`, 1))), expectedStopReason: coreadapters.StopReasonBudget, expectedSessionID: "sess-9", expectedCostUSD: 0.4},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{err: testCase.hostError}
			sink := &sidecarCoreRecordingSink{}

			result, _ := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

			if result.StopReason != testCase.expectedStopReason || result.SessionID != testCase.expectedSessionID || result.Usage.CostUSD != testCase.expectedCostUSD {
				t.Errorf("expected stop %s, session %q, cost %v; got %+v", testCase.expectedStopReason, testCase.expectedSessionID, testCase.expectedCostUSD, result)
			}
			if testCase.expectedSessionID != "" && result.FinalText != "partial" {
				t.Errorf("expected the partial final text, got %q", result.FinalText)
			}
			events := sink.recordedEvents()
			expectedTypes := sidecarCoreClosingEvents
			if testCase.expectErrorEvent {
				expectedTypes = sidecarCoreFailedRunEvents
			}
			assertEventTypes(t, events, expectedTypes)
			expectedRecordedSession := testCase.expectedSessionID
			if expectedRecordedSession == "" {
				expectedRecordedSession = sidecarCoreFailedSessionPrefix + sidecarCoreTestRunID
			}
			runFinished := sidecarCoreLastRunFinished(t, events)
			if runFinished.SessionID != expectedRecordedSession || runFinished.StopReason != testCase.expectedStopReason || runFinished.Usage.CostUSD != testCase.expectedCostUSD {
				t.Errorf("expected run_finished session %q, stop %s, cost %v; got %+v", expectedRecordedSession, testCase.expectedStopReason, testCase.expectedCostUSD, runFinished)
			}
			if sidecarCoreUsageEvent(t, events).CostUSD != testCase.expectedCostUSD {
				t.Errorf("expected the usage event cost %v, got %+v", testCase.expectedCostUSD, sidecarCoreUsageEvent(t, events))
			}
		})
	}

	t.Run("budget returns no error (E20)", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{err: sharederrors.NewErrSidecarBudgetExceeded(sidecarCoreMethodAgentRun, "budget", json.RawMessage(sidecarCorePartialBudgetData))}

		_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

		if err != nil {
			t.Errorf("expected a budget stop to return no error, got %v", err)
		}
	})
}

// T17 (R13, D05; spec E21): host gate_decision events are dropped silently; host usage events are rejected.
func TestHostGateDecisionEventsAreDroppedSilently(t *testing.T) {
	t.Run("gate_decision is dropped", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
			steps:      []sidecarCoreFakeStep{sidecarCoreNotifyStep(sidecarCoreTestRunID, "gate_decision", `{"tool_name":"Write","decision":"allow","reason":"host says so"}`)},
			resultJSON: sidecarCoreDefaultResultJSON,
		}
		sink := &sidecarCoreRecordingSink{}

		_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		assertEventTypes(t, sink.recordedEvents(), sidecarCoreClosingEvents)
	})

	t.Run("usage is rejected", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
			steps:      []sidecarCoreFakeStep{sidecarCoreNotifyStep(sidecarCoreTestRunID, "usage", `{"usage":{}}`)},
			resultJSON: sidecarCoreDefaultResultJSON,
		}
		sink := &sidecarCoreRecordingSink{}

		_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		assertEventTypes(t, sink.recordedEvents(), sidecarCoreFailedRunEvents)
		errorEvents := sidecarCoreErrorEvents(t, sink.recordedEvents())
		if len(errorEvents) != 1 || errorEvents[0].Code != coreadapters.SidecarEventRejectedCode {
			t.Errorf("expected one rejection event, got %+v", errorEvents)
		}
	})
}

// T18 (R17, R18, D08, D10; finder E36, E50): a caller cancel mid-run sends abort on a fresh 5 s context and still records the cost.
func TestRunCancelledMidRunAbortsAndRecordsCost(t *testing.T) {
	fixture := newSidecarCoreFixture()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{{action: cancel}}, resultJSON: sidecarCoreDefaultResultJSON}
	sink := &sidecarCoreRecordingSink{}
	callStartedAt := time.Now()

	result, err := fixture.adapter.Run(ctx, sidecarCoreBuilderRequest(), sink)

	assertAborted(t, result, err)
	abortCalls := fixture.client.callsTo(sidecarCoreMethodAgentAbort)
	if len(abortCalls) != 1 {
		t.Fatalf("expected one agent.abort, got %d", len(abortCalls))
	}
	if abortCalls[0].paramsJSON != `{"run_id":"`+sidecarCoreTestRunID+`"}` {
		t.Errorf("expected abort params naming the run, got %s", abortCalls[0].paramsJSON)
	}
	if abortCalls[0].contextErr != nil {
		t.Errorf("expected the abort context to be fresh (not cancelled), got %v", abortCalls[0].contextErr)
	}
	if !abortCalls[0].hasDeadline || abortCalls[0].deadline.After(callStartedAt.Add(sidecarCoreAbortCallLimit+time.Second)) {
		t.Errorf("expected the abort context to end within %v, got deadline=%t %v", sidecarCoreAbortCallLimit, abortCalls[0].hasDeadline, abortCalls[0].deadline)
	}
	events := sink.recordedEvents()
	assertEventTypes(t, events, sidecarCoreClosingEvents)
	runFinished := sidecarCoreLastRunFinished(t, events)
	if runFinished.StopReason != coreadapters.StopReasonAborted || runFinished.SessionID != sidecarCoreFailedSessionPrefix+sidecarCoreTestRunID {
		t.Errorf("expected run_finished aborted with the placeholder session, got %+v", runFinished)
	}
	if sidecarCoreUsageEvent(t, events).Model != testModel {
		t.Errorf("expected zero usage with the request model, got %+v", sidecarCoreUsageEvent(t, events))
	}
}

// T19 (R17; spec E22; review F02): a sink failure inside a handler stops the run, sends abort and stops every
// further Emit. A gate request that arrives after the failure is denied without asking the decider.
func TestRunStopsWhenSinkFailsInsideHandler(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps: []sidecarCoreFakeStep{
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "assistant_text", `{"text":"one"}`),
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "assistant_text", `{"text":"two"}`),
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "run_finished", `{}`),
			sidecarCoreGateStep(sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "Read", `{"file_path":"a.ts"}`)),
		},
		resultJSON: sidecarCoreDefaultResultJSON,
	}
	sink := &sidecarCoreRecordingSink{failOnCall: 2}

	result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected the sink error, got %v", err)
	}
	if result.StopReason != coreadapters.StopReasonError {
		t.Errorf("expected stop reason error, got %q", result.StopReason)
	}
	if len(fixture.client.callsTo(sidecarCoreMethodAgentAbort)) != 1 {
		t.Errorf("expected one agent.abort, got %d", len(fixture.client.callsTo(sidecarCoreMethodAgentAbort)))
	}
	if sink.emitCallCount() != 2 {
		t.Errorf("expected Emit to stop after the failure (2 calls), got %d: %v", sink.emitCallCount(), eventTypesOf(sink.recordedEvents()))
	}
	decision := sidecarCoreDecisionOf(t, sidecarCoreOnlyAnswer(t, fixture.client))
	if decision.Allow || decision.Capture || decision.Rule != sharedmodels.RuleInvalidRequest {
		t.Errorf("expected a deny invalid_request for a gate request after the sink failed, got %+v", decision)
	}
	if len(fixture.decider.recordedRequests()) != 0 {
		t.Errorf("expected the decider not to be asked after the sink failed, got %d requests", len(fixture.decider.recordedRequests()))
	}
}

// T20 (R07, R18; spec E23, E24; finder E22): a sink failure on a framing event is returned and nothing more is emitted.
func TestRunSinkFailuresOnFramingEvents(t *testing.T) {
	t.Run("run_started fails (E23)", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		sink := &sidecarCoreRecordingSink{failOnCall: 1}

		result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)
		_, retryError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

		if !errors.Is(err, testutil.ErrDiskFull) || result.StopReason != coreadapters.StopReasonError {
			t.Errorf("expected the sink error and stop error, got %+v, %v", result, err)
		}
		if len(fixture.client.callsTo(sidecarCoreMethodAgentRun)) != 1 {
			t.Errorf("expected agent.run only for the retry, got %d calls", len(fixture.client.callsTo(sidecarCoreMethodAgentRun)))
		}
		if retryError != nil {
			t.Errorf("expected the run to be unregistered so the id can run again, got %v", retryError)
		}
	})

	testCases := []struct {
		name               string
		failOnCall         int
		expectedEmitCalls  int
		expectedEventTypes []string
	}{
		{name: "usage fails, run_finished not attempted (E24)", failOnCall: 2, expectedEmitCalls: 2, expectedEventTypes: []string{"run_started"}},
		{name: "run_finished fails and is not retried", failOnCall: 3, expectedEmitCalls: 3, expectedEventTypes: []string{"run_started", "usage"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			sink := &sidecarCoreRecordingSink{failOnCall: testCase.failOnCall}

			_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected the sink error, got %v", err)
			}
			if sink.emitCallCount() != testCase.expectedEmitCalls {
				t.Errorf("expected %d Emit calls, got %d", testCase.expectedEmitCalls, sink.emitCallCount())
			}
			assertEventTypes(t, sink.recordedEvents(), testCase.expectedEventTypes)
		})
	}
}

// T21 (R19, §4.5 rows 5–8; spec E35–E37; finder E04, E37): host errors map to stop reasons, errors, exit codes and error events; none sends abort.
func TestRunMapsHostErrorsToStopReasons(t *testing.T) {
	crashError := sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil)
	callFailedError := sharederrors.NewErrSidecarCallFailed(sidecarCoreMethodAgentRun, "bad params", -32602, nil)
	tooLargeError := sharederrors.NewErrSidecarMessageTooLarge(sidecarCoreMethodAgentRun, 9000000, 8388608)
	testCases := []struct {
		name               string
		hostError          error
		expectedStopReason string
		expectedSame       bool // the error is returned unchanged
		expectedExitCode   int  // 0 means no error is returned
		expectedEventCode  string
	}{
		{name: "upstream becomes ErrCoreUpstream (E35)", hostError: sharederrors.NewErrSidecarUpstream(sidecarCoreMethodAgentRun, "overloaded", nil), expectedStopReason: coreadapters.StopReasonError, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedEventCode: "core_upstream_error"},
		{name: "budget (E36)", hostError: sharederrors.NewErrSidecarBudgetExceeded(sidecarCoreMethodAgentRun, "budget", nil), expectedStopReason: coreadapters.StopReasonBudget},
		{name: "run aborted (E36)", hostError: sharederrors.NewErrSidecarRunAborted(sidecarCoreMethodAgentRun, "aborted", nil), expectedStopReason: coreadapters.StopReasonAborted, expectedSame: true, expectedExitCode: sharederrors.ExitCodeCancelled, expectedEventCode: "sidecar_run_aborted"},
		{name: "crash (E37)", hostError: crashError, expectedStopReason: coreadapters.StopReasonError, expectedSame: true, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedEventCode: "sidecar_crashed"},
		{name: "call failed", hostError: callFailedError, expectedStopReason: coreadapters.StopReasonError, expectedSame: true, expectedExitCode: sharederrors.ExitCodeInternalError, expectedEventCode: "sidecar_call_failed"},
		{name: "message too large", hostError: tooLargeError, expectedStopReason: coreadapters.StopReasonError, expectedSame: true, expectedExitCode: sharederrors.ExitCodeInternalError, expectedEventCode: "sidecar_message_too_large"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{err: testCase.hostError}
			sink := &sidecarCoreRecordingSink{}

			result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

			if result.StopReason != testCase.expectedStopReason {
				t.Errorf("expected stop reason %s, got %q", testCase.expectedStopReason, result.StopReason)
			}
			if testCase.expectedExitCode == 0 && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
			if testCase.expectedExitCode != 0 {
				sidecarCoreAssertExitCode(t, err, testCase.expectedExitCode)
			}
			if testCase.expectedSame && !errors.Is(err, testCase.hostError) {
				t.Errorf("expected the host error unchanged, got %v", err)
			}
			errorEvents := sidecarCoreErrorEvents(t, sink.recordedEvents())
			if testCase.expectedEventCode == "" && len(errorEvents) != 0 {
				t.Errorf("expected no error event, got %+v", errorEvents)
			}
			if testCase.expectedEventCode != "" && (len(errorEvents) != 1 || errorEvents[0].Code != testCase.expectedEventCode || errorEvents[0].Message != err.Error()) {
				t.Errorf("expected one error event with code %s and the error's message, got %+v", testCase.expectedEventCode, errorEvents)
			}
			if len(fixture.client.callsTo(sidecarCoreMethodAgentAbort)) != 0 {
				t.Errorf("expected no abort for a host error")
			}
		})
	}

	t.Run("plain error without a code gets sidecar_error (§4.5 row 8)", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		plainError := errors.New("boom")
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{err: plainError}
		sink := &sidecarCoreRecordingSink{}

		result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

		if !errors.Is(err, plainError) || result.StopReason != coreadapters.StopReasonError {
			t.Errorf("expected the plain error unchanged and stop error, got %+v, %v", result, err)
		}
		errorEvents := sidecarCoreErrorEvents(t, sink.recordedEvents())
		if len(errorEvents) != 1 || errorEvents[0].Code != "sidecar_error" || errorEvents[0].Message != "boom" {
			t.Errorf("expected one error event with code sidecar_error and message boom, got %+v", errorEvents)
		}
	})

	t.Run("upstream message is carried (E35)", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{err: sharederrors.NewErrSidecarUpstream(sidecarCoreMethodAgentRun, "overloaded", nil)}

		_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

		var upstreamError *sharederrors.ErrCoreUpstream
		if !errors.As(err, &upstreamError) || err.Error() != "the agent core failed: overloaded" {
			t.Errorf("expected ErrCoreUpstream \"the agent core failed: overloaded\", got %v", err)
		}
	})
}

// T22 (R18; spec E38): a failed resumed run is recorded under the resumed session id.
func TestFailedRunUsesResumeSessionIdentifier(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{err: sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil)}
	request := sidecarCoreBuilderRequest()
	request.ResumeSessionID = "sess-1"
	sink := &sidecarCoreRecordingSink{}

	result, _ := fixture.adapter.Run(context.Background(), request, sink)

	events := sink.recordedEvents()
	assertEventTypes(t, events, sidecarCoreFailedRunEvents)
	if len(events) == 0 {
		t.Fatal("expected events, got none")
	}
	var runStarted eventadapters.RunStartedData
	decodeEventData(t, events[0], &runStarted)
	if runStarted.ResumeSessionID != "sess-1" {
		t.Errorf("expected run_started to name the resumed session, got %+v", runStarted)
	}
	runFinished := sidecarCoreLastRunFinished(t, events)
	if runFinished.SessionID != "sess-1" || runFinished.ResumedFromSessionID != "sess-1" {
		t.Errorf("expected session_id and resumed_from_session_id sess-1, got %+v", runFinished)
	}
	if result.SessionID != "" || result.Usage.InputTokens != 0 || result.Usage.CostUSD != 0 {
		t.Errorf("expected no session id and zero usage in the result, got %+v", result)
	}
}

// T23 (R20; spec E34; finder E36): a failed abort is recorded as abort_failed and the outcome is kept.
func TestAbortFailureIsRecordedAndOutcomeKept(t *testing.T) {
	testCases := []struct {
		name                  string
		abortError            error
		abortResultJSON       string
		expectAbortFailed     bool
		expectedEventTypeList []string
	}{
		{name: "abort fails", abortError: sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil), expectAbortFailed: true, expectedEventTypeList: []string{"run_started", "error", "usage", "run_finished"}},
		{name: "abort answers aborted false", abortResultJSON: `{"aborted":false}`, expectedEventTypeList: sidecarCoreClosingEvents},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			fixture.client.abortError = testCase.abortError
			fixture.client.abortResultJSON = testCase.abortResultJSON
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{{action: cancel}}, resultJSON: sidecarCoreDefaultResultJSON}
			sink := &sidecarCoreRecordingSink{}

			result, err := fixture.adapter.Run(ctx, sidecarCoreBuilderRequest(), sink)

			assertAborted(t, result, err)
			assertEventTypes(t, sink.recordedEvents(), testCase.expectedEventTypeList)
			errorEvents := sidecarCoreErrorEvents(t, sink.recordedEvents())
			if testCase.expectAbortFailed && (len(errorEvents) != 1 || errorEvents[0].Code != coreadapters.AbortFailedCode) {
				t.Errorf("expected one %s error event, got %+v", coreadapters.AbortFailedCode, errorEvents)
			}
		})
	}

	t.Run("no abort_failed event once the sink is broken (row 1)", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.client.abortError = sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil)
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
			steps:      []sidecarCoreFakeStep{sidecarCoreNotifyStep(sidecarCoreTestRunID, "assistant_text", `{"text":"x"}`)},
			resultJSON: sidecarCoreDefaultResultJSON,
		}
		sink := &sidecarCoreRecordingSink{failOnCall: 2}

		_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the sink error, got %v", err)
		}
		if sink.emitCallCount() != 2 {
			t.Errorf("expected no Emit after the sink failed, got %d calls", sink.emitCallCount())
		}
	})
}

// T30 (R21, D14; spec E39, E40; finder E42): Fork checks both ids, maps upstream errors, and works while a run is active.
func TestForkValidatesIdentifiersAndMapsErrors(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.client.forkResultJSON = `{"session_id":"sess-2"}`

		forkID, err := fixture.adapter.Fork(context.Background(), "sess-1")

		if err != nil || forkID != "sess-2" {
			t.Fatalf("expected sess-2, got %q, %v", forkID, err)
		}
		forkCalls := fixture.client.callsTo(sidecarCoreMethodAgentFork)
		if len(forkCalls) != 1 || forkCalls[0].paramsJSON != `{"session_id":"sess-1"}` {
			t.Errorf("expected one agent.fork with only the session id, got %+v", forkCalls)
		}
	})

	for _, badSessionID := range []string{"", "a/b"} {
		t.Run("bad source id "+badSessionID, func(t *testing.T) {
			fixture := newSidecarCoreFixture()

			_, err := fixture.adapter.Fork(context.Background(), badSessionID)

			sidecarCoreAssertInvalidInput(t, err, "session_id")
			if fixture.starter.startCalls() != 0 {
				t.Errorf("expected no start, got %d", fixture.starter.startCalls())
			}
		})
	}

	testCases := []struct {
		name           string
		forkResultJSON string
		forkError      error
		expectUpstream bool
	}{
		{name: "blank returned id", forkResultJSON: `{"session_id":""}`},
		{name: "same id returned", forkResultJSON: `{"session_id":"sess-1"}`},
		{name: "traversal id returned", forkResultJSON: `{"session_id":"../x"}`},
		{name: "upstream error", forkError: sharederrors.NewErrSidecarUpstream(sidecarCoreMethodAgentFork, "no such session", nil), expectUpstream: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.forkResultJSON = testCase.forkResultJSON
			fixture.client.forkError = testCase.forkError

			_, err := fixture.adapter.Fork(context.Background(), "sess-1")

			var upstreamError *sharederrors.ErrCoreUpstream
			var violationError *sharederrors.ErrSidecarProtocolViolation
			if testCase.expectUpstream && !errors.As(err, &upstreamError) {
				t.Errorf("expected ErrCoreUpstream, got %v", err)
			}
			if !testCase.expectUpstream && !errors.As(err, &violationError) {
				t.Errorf("expected ErrSidecarProtocolViolation, got %v", err)
			}
		})
	}

	t.Run("fork while a run is active does not block (finder E42)", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.client.forkResultJSON = `{"session_id":"sess-2"}`
		var forkID string
		var forkError error
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
			steps:      []sidecarCoreFakeStep{{action: func() { forkID, forkError = fixture.adapter.Fork(context.Background(), "sess-1") }}},
			resultJSON: sidecarCoreDefaultResultJSON,
		}

		_, runError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

		if runError != nil || forkError != nil || forkID != "sess-2" {
			t.Errorf("expected the run and the fork to succeed, got run=%v fork=%q,%v", runError, forkID, forkError)
		}
	})
}

// T31 (R22; spec E41, E42): Close is idempotent and refuses later calls without starting.
func TestCloseIsIdempotentAndBlocksLaterCalls(t *testing.T) {
	t.Run("close before any run, twice, then Run and Fork", func(t *testing.T) {
		fixture := newSidecarCoreFixture()

		firstClose := fixture.adapter.Close(context.Background())
		secondClose := fixture.adapter.Close(context.Background())
		_, runError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})
		_, forkError := fixture.adapter.Fork(context.Background(), "sess-1")

		if firstClose != nil || secondClose != nil {
			t.Errorf("expected nil from both Close calls, got %v and %v", firstClose, secondClose)
		}
		for _, err := range []error{runError, forkError} {
			var closedError *sharederrors.ErrSidecarClosed
			if !errors.As(err, &closedError) {
				t.Errorf("expected ErrSidecarClosed, got %v", err)
				continue
			}
			sidecarCoreAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
		}
		if fixture.starter.startCalls() != 0 {
			t.Errorf("expected the starter never to be called, got %d", fixture.starter.startCalls())
		}
	})

	t.Run("close after a run closes the client once", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		_, runError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

		firstClose := fixture.adapter.Close(context.Background())
		secondClose := fixture.adapter.Close(context.Background())

		if runError != nil || firstClose != nil || secondClose != nil {
			t.Errorf("expected no errors, got run=%v close=%v,%v", runError, firstClose, secondClose)
		}
		if fixture.client.closeCalls() != 1 {
			t.Errorf("expected the client to be closed once, got %d", fixture.client.closeCalls())
		}
	})
}

// T32 (R23; spec E43, E47): events reach only their own run's sink, and run_started never overlaps a host event.
func TestEventsOfOneRunNeverReachAnotherRunsSink(t *testing.T) {
	t.Run("events for run A during run B go to A (E43)", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		runBSink := &sidecarCoreRecordingSink{}
		var runBError error
		fixture.client.setRunScript("run-a", sidecarCoreFakeRunScript{
			steps: []sidecarCoreFakeStep{{action: func() {
				_, runBError = fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID("run-b"), runBSink)
			}}},
			resultJSON: sidecarCoreResultJSON("sess-a", "completed"),
		})
		fixture.client.setRunScript("run-b", sidecarCoreFakeRunScript{
			steps: []sidecarCoreFakeStep{
				sidecarCoreNotifyStep("run-a", "assistant_text", `{"text":"for A"}`),
				sidecarCoreNotifyStep("run-b", "assistant_text", `{"text":"for B"}`),
			},
			resultJSON: sidecarCoreResultJSON("sess-b", "completed"),
		})
		runASink := &sidecarCoreRecordingSink{}

		_, runAError := fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID("run-a"), runASink)

		if runAError != nil || runBError != nil {
			t.Fatalf("expected both runs to succeed, got %v and %v", runAError, runBError)
		}
		for _, check := range []struct {
			sink         *sidecarCoreRecordingSink
			runID        string
			expectedText string
		}{{runASink, "run-a", `{"text":"for A"}`}, {runBSink, "run-b", `{"text":"for B"}`}} {
			events := check.sink.recordedEvents()
			assertEventTypes(t, events, []string{"run_started", "assistant_text", "usage", "run_finished"})
			for _, event := range events {
				if event.RunID != check.runID {
					t.Errorf("%s sink got an event of %s", check.runID, event.RunID)
				}
			}
			if len(events) == 4 && compactJSON(t, events[1].Data) != check.expectedText {
				t.Errorf("%s sink: expected %s, got %s", check.runID, check.expectedText, events[1].Data)
			}
		}
	})

	t.Run("a host event sent while run_started is emitted waits for it (E47)", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		notificationDone := make(chan struct{})
		sink := &sidecarCoreOverlapSink{
			onRunStarted: func() {
				handlers := fixture.starter.capturedHandlers()
				go func() {
					if handlers.OnNotification != nil {
						handlers.OnNotification(sidecarCoreNotificationEvent, json.RawMessage(sidecarCoreEventParams(sidecarCoreTestRunID, "assistant_text", `{"text":"early"}`)))
					}
					close(notificationDone)
				}()
				select {
				case <-notificationDone:
				case <-time.After(sidecarCoreOverlapWait):
				}
			},
		}
		waitForNotification := func() {
			select {
			case <-notificationDone:
			case <-time.After(sidecarCoreNotificationWaitLimit):
			}
		}
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{{action: waitForNotification}}, resultJSON: sidecarCoreDefaultResultJSON}

		_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if sink.maximumInFlight() != 1 {
			t.Errorf("expected sink calls never to overlap, got %d at once", sink.maximumInFlight())
		}
		assertEventTypes(t, sink.recordedEvents(), []string{"run_started", "assistant_text", "usage", "run_finished"})
	})
}

// sidecarCoreOverlapWait bounds how long run_started's Emit waits for a host event that must not get through.
const sidecarCoreOverlapWait = 50 * time.Millisecond

// sidecarCoreNotificationWaitLimit bounds how long the fake host waits for the early host event, so a broken adapter fails instead of hanging.
const sidecarCoreNotificationWaitLimit = 2 * time.Second

// sidecarCoreOverlapSink records events and the largest number of Emit calls running at once.
type sidecarCoreOverlapSink struct {
	mutex        sync.Mutex
	events       []eventadapters.Event
	inFlight     int
	maxInFlight  int
	onRunStarted func()
}

// Emit records the event; for run_started it first runs onRunStarted while still counted as in flight.
func (sink *sidecarCoreOverlapSink) Emit(event eventadapters.Event) error {
	sink.mutex.Lock()
	sink.inFlight++
	if sink.inFlight > sink.maxInFlight {
		sink.maxInFlight = sink.inFlight
	}
	sink.events = append(sink.events, event)
	sink.mutex.Unlock()

	if event.Type == eventadapters.EventTypeRunStarted && sink.onRunStarted != nil {
		sink.onRunStarted()
	}

	sink.mutex.Lock()
	sink.inFlight--
	sink.mutex.Unlock()
	return nil
}

func (sink *sidecarCoreOverlapSink) recordedEvents() []eventadapters.Event {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	return append([]eventadapters.Event{}, sink.events...)
}

func (sink *sidecarCoreOverlapSink) maximumInFlight() int {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	return sink.maxInFlight
}

// T33 (R02, R23, D13; finder E15, E33): two concurrent runs share one start and both finish correctly (run with -race).
func TestSidecarCoreAdapterIsRaceFree(t *testing.T) {
	fixture := newSidecarCoreFixture()
	runIDs := []string{"run-a", "run-b"}
	for _, runID := range runIDs {
		fixture.client.setRunScript(runID, sidecarCoreFakeRunScript{
			steps: []sidecarCoreFakeStep{
				sidecarCoreNotifyStep(runID, "assistant_text", `{"text":"`+runID+`"}`),
				sidecarCoreGateStep(sidecarCoreGateParams(runID, "build", "builder", "Read", `{"file_path":"a.ts"}`)),
			},
			resultJSON: sidecarCoreResultJSON("sess-"+runID, "completed"),
		})
	}
	sinks := []*sidecarCoreRecordingSink{{}, {}}
	results := make([]coreadapters.AgentRunResult, len(runIDs))
	runErrors := make([]error, len(runIDs))
	var waitGroup sync.WaitGroup

	for index := range runIDs {
		waitGroup.Add(1)
		go func(runIndex int) {
			defer waitGroup.Done()
			results[runIndex], runErrors[runIndex] = fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID(runIDs[runIndex]), sinks[runIndex])
		}(index)
	}
	waitGroup.Wait()

	if fixture.starter.startCalls() != 1 {
		t.Errorf("expected exactly one start for two concurrent first runs, got %d", fixture.starter.startCalls())
	}
	for index, runID := range runIDs {
		if runErrors[index] != nil || results[index].SessionID != "sess-"+runID {
			t.Errorf("%s: expected session sess-%s, got %+v, %v", runID, runID, results[index], runErrors[index])
		}
		assertEventTypes(t, sinks[index].recordedEvents(), []string{"run_started", "assistant_text", "gate_decision", "usage", "run_finished"})
		for _, event := range sinks[index].recordedEvents() {
			if event.RunID != runID {
				t.Errorf("%s sink got an event of %s", runID, event.RunID)
			}
		}
	}
	if len(fixture.decider.recordedRequests()) != 2 {
		t.Errorf("expected the decider to be asked twice, got %d", len(fixture.decider.recordedRequests()))
	}
}

// T38 (R04, D18; finder E06): an absolute working directory with spaces or .. is sent unchanged.
func TestRunSendsWorkingDirectoryUnchanged(t *testing.T) {
	for _, workingDirectory := range []string{"/work/my demo", "/work/demo/../other"} {
		t.Run(workingDirectory, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			request := sidecarCoreBuilderRequest()
			request.WorkingDirectory = workingDirectory

			_, err := fixture.adapter.Run(context.Background(), request, &sidecarCoreRecordingSink{})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			params := sidecarCoreDecodeRunParams(t, fixture.client)
			if string(params["working_directory"]) != string(sidecarCoreQuote(workingDirectory)) {
				t.Errorf("expected working_directory %q unchanged, got %s", workingDirectory, params["working_directory"])
			}
		})
	}
}

// T39 (R17, §4.5 row 4; finder E10): a deadline that passes during agent.run aborts the run with the context's error.
func TestRunWithDeadlinePassingMidRunAborts(t *testing.T) {
	fixture := newSidecarCoreFixture()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{{waitForCallDone: true}}, resultJSON: sidecarCoreDefaultResultJSON}
	sink := &sidecarCoreRecordingSink{}

	result, err := fixture.adapter.Run(ctx, sidecarCoreBuilderRequest(), sink)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected context.DeadlineExceeded, got %v", err)
	}
	if result.StopReason != coreadapters.StopReasonAborted {
		t.Errorf("expected stop reason aborted, got %q", result.StopReason)
	}
	if len(fixture.client.callsTo(sidecarCoreMethodAgentAbort)) != 1 {
		t.Errorf("expected one agent.abort, got %d", len(fixture.client.callsTo(sidecarCoreMethodAgentAbort)))
	}
	assertEventTypes(t, sink.recordedEvents(), sidecarCoreClosingEvents)
}

// T40 (R22, R23; finder E16, E17): Close during an active run does not deadlock; the run ends with the closed error and closing events.
func TestCloseDuringActiveRunEndsTheRunWithoutDeadlock(t *testing.T) {
	fixture := newSidecarCoreFixture()
	var closeError error
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps:      []sidecarCoreFakeStep{{action: func() { closeError = fixture.adapter.Close(context.Background()) }}},
		resultJSON: sidecarCoreDefaultResultJSON,
	}
	sink := &sidecarCoreRecordingSink{}

	result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

	if closeError != nil {
		t.Errorf("expected Close to succeed, got %v", closeError)
	}
	var closedError *sharederrors.ErrSidecarClosed
	if !errors.As(err, &closedError) || result.StopReason != coreadapters.StopReasonError {
		t.Errorf("expected ErrSidecarClosed and stop error, got %+v, %v", result, err)
	}
	assertEventTypes(t, sink.recordedEvents(), sidecarCoreFailedRunEvents)
	if fixture.client.closeCalls() != 1 {
		t.Errorf("expected the client to be closed once, got %d", fixture.client.closeCalls())
	}
}

// T41 (R22; finder E18): a failing client Close is returned once; the adapter is closed anyway.
func TestCloseReturnsClientCloseErrorOnce(t *testing.T) {
	fixture := newSidecarCoreFixture()
	clientCloseError := errors.New("could not stop the sidecar")
	fixture.client.closeError = clientCloseError
	_, runError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

	firstClose := fixture.adapter.Close(context.Background())
	secondClose := fixture.adapter.Close(context.Background())
	_, laterRunError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

	if runError != nil {
		t.Fatalf("expected the first run to succeed, got %v", runError)
	}
	if !errors.Is(firstClose, clientCloseError) {
		t.Errorf("expected the client's close error, got %v", firstClose)
	}
	if secondClose != nil {
		t.Errorf("expected nil from the second Close, got %v", secondClose)
	}
	var closedError *sharederrors.ErrSidecarClosed
	if !errors.As(laterRunError, &closedError) {
		t.Errorf("expected ErrSidecarClosed after Close, got %v", laterRunError)
	}
}

// T42 (R02, R06; finder E20, E52): a run id can run again once its run has ended, on the same sidecar.
func TestRunReusesIdentifierAfterRunFinishes(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.setRunScript(sidecarCoreTestRunID, sidecarCoreFakeRunScript{resultJSON: sidecarCoreResultJSON("sess-1", "done")})

	_, violationError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})
	fixture.client.setRunScript(sidecarCoreTestRunID, sidecarCoreFakeRunScript{resultJSON: sidecarCoreDefaultResultJSON})
	firstResult, firstError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})
	secondResult, secondError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

	var protocolError *sharederrors.ErrSidecarProtocolViolation
	if !errors.As(violationError, &protocolError) {
		t.Fatalf("expected the first run to fail with a protocol violation, got %v", violationError)
	}
	if firstError != nil || secondError != nil || firstResult.SessionID != "sess-1" || secondResult.SessionID != "sess-1" {
		t.Errorf("expected both repeated runs to succeed, got %+v,%v and %+v,%v", firstResult, firstError, secondResult, secondError)
	}
	if fixture.starter.startCalls() != 1 {
		t.Errorf("expected one start for three runs, got %d", fixture.starter.startCalls())
	}
}

// T43 (R18, R20; finder E23): a sink failure on a closing error event is returned and nothing more is emitted.
func TestRunReturnsFirstSinkErrorOnClosingErrorEvents(t *testing.T) {
	t.Run("error event of an upstream failure", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{err: sharederrors.NewErrSidecarUpstream(sidecarCoreMethodAgentRun, "overloaded", nil)}
		sink := &sidecarCoreRecordingSink{failOnCall: 2}

		_, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the sink error, got %v", err)
		}
		if sink.emitCallCount() != 2 {
			t.Errorf("expected no Emit after the failed error event, got %d calls", sink.emitCallCount())
		}
	})

	t.Run("abort_failed event", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		fixture.client.abortError = sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil)
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{{action: cancel}}, resultJSON: sidecarCoreDefaultResultJSON}
		sink := &sidecarCoreRecordingSink{failOnCall: 2}

		_, err := fixture.adapter.Run(ctx, sidecarCoreBuilderRequest(), sink)

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the sink error, got %v", err)
		}
		if sink.emitCallCount() != 2 {
			t.Errorf("expected no Emit after the failed abort_failed event, got %d calls", sink.emitCallCount())
		}
	})
}

// T44 (R09; finder E40): a session id of exactly 128 characters is accepted.
func TestRunAcceptsSessionIdentifierOfExactly128Characters(t *testing.T) {
	fixture := newSidecarCoreFixture()
	longSessionID := strings.Repeat("s", 128)
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: sidecarCoreResultJSON(longSessionID, "completed")}

	result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

	if err != nil || result.SessionID != longSessionID {
		t.Errorf("expected the 128-character session id to be accepted, got %q, %v", result.SessionID, err)
	}
}

// T45 (R09, §4.5 row 2; finder E41): a valid result with stop reason budget or aborted is a normal result.
func TestRunReturnsBudgetOrAbortedResultWithoutError(t *testing.T) {
	for _, stopReason := range []string{coreadapters.StopReasonBudget, coreadapters.StopReasonAborted, coreadapters.StopReasonError} {
		t.Run(stopReason, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{resultJSON: sidecarCoreResultJSON("sess-1", stopReason)}
			sink := &sidecarCoreRecordingSink{}

			result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), sink)

			if err != nil || result.StopReason != stopReason || result.SessionID != "sess-1" {
				t.Errorf("expected stop reason %s with no error, got %+v, %v", stopReason, result, err)
			}
			assertEventTypes(t, sink.recordedEvents(), sidecarCoreClosingEvents)
		})
	}
}

// T46 (R21, by analogy with R05; finder E43): Fork with a context that is already done calls nothing.
func TestForkWithCancelledContextCallsNothing(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.forkResultJSON = `{"session_id":"sess-2"}`
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	forkID, err := fixture.adapter.Fork(ctx, "sess-1")

	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
	if forkID != "" {
		t.Errorf("expected no fork id, got %q", forkID)
	}
	if len(fixture.client.callsTo(sidecarCoreMethodAgentFork)) != 0 {
		t.Errorf("expected no agent.fork call, got %d", len(fixture.client.callsTo(sidecarCoreMethodAgentFork)))
	}
}
