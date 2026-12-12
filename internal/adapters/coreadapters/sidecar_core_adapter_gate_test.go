package coreadapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// sidecarCoreWriteInput is the tool input of the gate examples.
const sidecarCoreWriteInput = `{"file_path":".forge/judge/x","content":"secret plan"}`

// sidecarCoreGateRequestForRun is the builder request with a short tool list, so Bash is not allowed.
func sidecarCoreGateRequestForRun() coreadapters.AgentRunRequest {
	request := sidecarCoreBuilderRequest()
	request.AllowedTools = []string{"Read", "Write"}
	return request
}

// sidecarCoreRunWithGateSteps runs one builder run whose host sends these steps, and returns the sink.
func sidecarCoreRunWithGateSteps(t *testing.T, fixture *sidecarCoreFixture, steps []sidecarCoreFakeStep) (*sidecarCoreRecordingSink, error) {
	t.Helper()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: steps, resultJSON: sidecarCoreDefaultResultJSON}
	sink := &sidecarCoreRecordingSink{}
	_, err := fixture.adapter.Run(context.Background(), sidecarCoreGateRequestForRun(), sink)
	return sink, err
}

// sidecarCoreGateDecisionEvents decodes the data of every gate_decision event, in order.
func sidecarCoreGateDecisionEvents(t *testing.T, events []eventadapters.Event) []eventadapters.GateDecisionData {
	t.Helper()
	decisionEvents := []eventadapters.GateDecisionData{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeGateDecision {
			continue
		}
		var decisionData eventadapters.GateDecisionData
		decodeEventData(t, event, &decisionData)
		decisionEvents = append(decisionEvents, decisionData)
	}
	return decisionEvents
}

// T24 (R14, D04; spec E25–E29; finder E31, E34, E35): a gate request that does not match the run is denied without asking the decider.
func TestGateDeniesRequestsThatDoNotMatchTheRun(t *testing.T) {
	testCases := []struct {
		name              string
		params            string
		expectedRule      string
		expectDenyEvent   bool
		expectNoGateEvent bool
	}{
		{name: "params are not JSON (E25)", params: `{bad json`, expectedRule: sharedmodels.RuleInvalidRequest, expectNoGateEvent: true},
		{name: "input_json missing (E25)", params: sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "Write", ""), expectedRule: sharedmodels.RuleInvalidRequest},
		{name: "input_json null", params: sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "Write", "null"), expectedRule: sharedmodels.RuleInvalidRequest},
		{name: "empty tool name", params: sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "", sidecarCoreWriteInput), expectedRule: sharedmodels.RuleInvalidRequest},
		{name: "unknown run (E26)", params: sidecarCoreGateParams("run-unknown", "build", "builder", "Write", sidecarCoreWriteInput), expectedRule: sharedmodels.RuleInvalidRequest, expectNoGateEvent: true},
		{name: "claims deploy phase (E27)", params: sidecarCoreGateParams(sidecarCoreTestRunID, "deploy", "builder", "Write", sidecarCoreWriteInput), expectedRule: sharedmodels.RuleInvalidRequest, expectDenyEvent: true},
		{name: "claims judge profile (E28)", params: sidecarCoreGateParams(sidecarCoreTestRunID, "build", "judge", "Write", sidecarCoreWriteInput), expectedRule: sharedmodels.RuleInvalidRequest, expectDenyEvent: true},
		{name: "tool not allowed (E29)", params: sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "Bash", `{"command":"ls"}`), expectedRule: sharedmodels.RuleToolNotAllowed, expectDenyEvent: true},
		{name: "tool name differs only in case", params: sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "write", sidecarCoreWriteInput), expectedRule: sharedmodels.RuleToolNotAllowed, expectDenyEvent: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()

			sink, err := sidecarCoreRunWithGateSteps(t, fixture, []sidecarCoreFakeStep{sidecarCoreGateStep(testCase.params)})

			if err != nil {
				t.Fatalf("expected the run to finish, got %v", err)
			}
			decision := sidecarCoreDecisionOf(t, sidecarCoreOnlyAnswer(t, fixture.client))
			if decision.Allow || decision.Capture || decision.Rule != testCase.expectedRule {
				t.Errorf("expected a deny with rule %s, got %+v", testCase.expectedRule, decision)
			}
			if len(fixture.decider.recordedRequests()) != 0 {
				t.Errorf("expected the decider not to be asked, got %d requests", len(fixture.decider.recordedRequests()))
			}
			decisionEvents := sidecarCoreGateDecisionEvents(t, sink.recordedEvents())
			if testCase.expectNoGateEvent && len(decisionEvents) != 0 {
				t.Errorf("expected no gate_decision event, got %+v", decisionEvents)
			}
			if testCase.expectDenyEvent && (len(decisionEvents) != 1 || decisionEvents[0].Decision != "deny") {
				t.Errorf("expected one deny gate_decision event, got %+v", decisionEvents)
			}
		})
	}
}

// T25 (R15, D04): the decider is asked with Forge's own phase and profile and the host's tool details; its answer is returned.
func TestGateAsksDeciderWithTheRunsPhaseAndProfile(t *testing.T) {
	fixture := newSidecarCoreFixture()
	deciderDecision := sharedmodels.ToolCallDecision{Allow: false, Rule: sharedmodels.RuleProtectedPath, Reason: "Write to .forge/judge/x is a protected path"}
	fixture.decider.decisions = []sharedmodels.ToolCallDecision{deciderDecision}
	params := `{"run_id":"` + sidecarCoreTestRunID + `","phase":"build","profile_name":"builder","tool_name":"Write","input_json":` + sidecarCoreWriteInput + `,"target_path":".forge/judge/x","effect_class":"write"}`

	_, err := sidecarCoreRunWithGateSteps(t, fixture, []sidecarCoreFakeStep{sidecarCoreGateStep(params)})

	if err != nil {
		t.Fatalf("expected the run to finish, got %v", err)
	}
	requests := fixture.decider.recordedRequests()
	if len(requests) != 1 {
		t.Fatalf("expected one decider request, got %d", len(requests))
	}
	request := requests[0]
	if request.Phase != string(sharedmodels.PhaseBuild) || request.ProfileName != sharedmodels.ProfileBuilder || request.ToolName != "Write" ||
		request.TargetPath != ".forge/judge/x" || request.EffectClass != sharedmodels.EffectWrite {
		t.Errorf("unexpected decider request: %+v", request)
	}
	if compactJSON(t, request.InputJSON) != sidecarCoreWriteInput {
		t.Errorf("expected the host's input, got %s", request.InputJSON)
	}
	if decision := sidecarCoreDecisionOf(t, sidecarCoreOnlyAnswer(t, fixture.client)); decision != deciderDecision {
		t.Errorf("expected the decider's answer %+v, got %+v", deciderDecision, decision)
	}
}

// T26 (R15; spec E30, E31): capture never allows, and without a decider every request is denied.
func TestGateTurnsCaptureIntoNoAllowAndDeniesWithoutDecider(t *testing.T) {
	gateParams := sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "Write", sidecarCoreWriteInput)

	t.Run("capture (E30)", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.decider.decisions = []sharedmodels.ToolCallDecision{{Allow: true, Capture: true, Rule: sharedmodels.RuleExternalWriteCaptured, Reason: "captured"}}

		sink, err := sidecarCoreRunWithGateSteps(t, fixture, []sidecarCoreFakeStep{sidecarCoreGateStep(gateParams)})

		if err != nil {
			t.Fatalf("expected the run to finish, got %v", err)
		}
		decision := sidecarCoreDecisionOf(t, sidecarCoreOnlyAnswer(t, fixture.client))
		if decision.Allow || !decision.Capture || decision.Rule != sharedmodels.RuleExternalWriteCaptured {
			t.Errorf("expected allow false, capture true, got %+v", decision)
		}
		decisionEvents := sidecarCoreGateDecisionEvents(t, sink.recordedEvents())
		if len(decisionEvents) != 1 || decisionEvents[0].Decision != "capture" {
			t.Errorf("expected one capture gate_decision event, got %+v", decisionEvents)
		}
	})

	t.Run("nil decider (E31)", func(t *testing.T) {
		client := newSidecarCoreFakeClient()
		client.defaultRunScript = sidecarCoreFakeRunScript{
			steps:      []sidecarCoreFakeStep{sidecarCoreGateStep(gateParams), sidecarCoreGateStep(sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "Read", `{"file_path":"a.ts"}`))},
			resultJSON: sidecarCoreDefaultResultJSON,
		}
		adapter := coreadapters.NewSidecarCoreAdapter(&sidecarCoreFakeStarter{client: client}, nil)

		_, err := adapter.Run(context.Background(), sidecarCoreGateRequestForRun(), &sidecarCoreRecordingSink{})

		if err != nil {
			t.Fatalf("expected the run to finish, got %v", err)
		}
		answers := client.recordedAnswers()
		if len(answers) != 2 {
			t.Fatalf("expected two answers, got %d", len(answers))
		}
		for _, answer := range answers {
			decision := sidecarCoreDecisionOf(t, answer)
			if decision.Allow || decision.Capture || decision.Rule != sharedmodels.RuleGateMisconfigured {
				t.Errorf("expected a deny with rule %s, got %+v", sharedmodels.RuleGateMisconfigured, decision)
			}
		}
	})
}

// T27 (R16, D05): every answer for an active run is recorded as one gate_decision event, without the tool input.
func TestGateEmitsOneDecisionEventPerAnswer(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.decider.decisions = []sharedmodels.ToolCallDecision{
		{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: "read is fine"},
		{Allow: false, Rule: sharedmodels.RuleProtectedPath, Reason: "protected"},
		{Allow: false, Capture: true, Rule: sharedmodels.RuleExternalWriteCaptured, Reason: "captured"},
	}
	gateParams := sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "Write", sidecarCoreWriteInput)
	steps := []sidecarCoreFakeStep{sidecarCoreGateStep(gateParams), sidecarCoreGateStep(gateParams), sidecarCoreGateStep(gateParams)}

	sink, err := sidecarCoreRunWithGateSteps(t, fixture, steps)

	if err != nil {
		t.Fatalf("expected the run to finish, got %v", err)
	}
	events := sink.recordedEvents()
	assertEventTypes(t, events, []string{"run_started", "gate_decision", "gate_decision", "gate_decision", "usage", "run_finished"})
	decisionEvents := sidecarCoreGateDecisionEvents(t, events)
	expectedDecisions := []eventadapters.GateDecisionData{
		{ToolName: "Write", Decision: "allow", Reason: "read is fine"},
		{ToolName: "Write", Decision: "deny", Reason: "protected"},
		{ToolName: "Write", Decision: "capture", Reason: "captured"},
	}
	for index, expected := range expectedDecisions {
		if index >= len(decisionEvents) || decisionEvents[index] != expected {
			t.Errorf("decision %d: expected %+v, got %+v", index, expected, decisionEvents)
		}
	}
	for _, event := range events {
		if event.Type == eventadapters.EventTypeGateDecision && strings.Contains(string(event.Data), "secret plan") {
			t.Errorf("expected no tool input in the gate_decision event, got %s", event.Data)
		}
	}
}

// T28 (R16, R17; spec E32): when the decision cannot be recorded the answer is a deny and the run stops.
func TestGateDeniesWhenDecisionCannotBeRecorded(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps:      []sidecarCoreFakeStep{sidecarCoreGateStep(sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "Read", `{"file_path":"a.ts"}`))},
		resultJSON: sidecarCoreDefaultResultJSON,
	}
	sink := &sidecarCoreRecordingSink{failOnCall: 2}

	result, err := fixture.adapter.Run(context.Background(), sidecarCoreGateRequestForRun(), sink)

	decision := sidecarCoreDecisionOf(t, sidecarCoreOnlyAnswer(t, fixture.client))
	if decision.Allow || decision.Capture || decision.Rule != sharedmodels.RuleInvalidRequest || decision.Reason != "the decision could not be recorded" {
		t.Errorf("expected a deny invalid_request \"the decision could not be recorded\", got %+v", decision)
	}
	if !errors.Is(err, testutil.ErrDiskFull) || result.StopReason != coreadapters.StopReasonError {
		t.Errorf("expected the sink error and stop error, got %+v, %v", result, err)
	}
	if len(fixture.client.callsTo(sidecarCoreMethodAgentAbort)) != 1 {
		t.Errorf("expected one agent.abort, got %d", len(fixture.client.callsTo(sidecarCoreMethodAgentAbort)))
	}
	if sink.emitCallCount() != 2 {
		t.Errorf("expected no Emit after the failure, got %d calls", sink.emitCallCount())
	}
}

// T29 (R14; spec E33): an unknown sidecar request method is an ErrInvalidInput naming method.
func TestUnknownSidecarRequestReturnsError(t *testing.T) {
	fixture := newSidecarCoreFixture()
	_, runError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})
	if runError != nil {
		t.Fatalf("expected the first run to start the sidecar, got %v", runError)
	}
	var handlers = fixture.starter.requireHandlers(t)

	answer, err := handlers.OnRequest("fs.write", json.RawMessage(`{"path":"/etc/passwd"}`))

	sidecarCoreAssertInvalidInput(t, err, "method")
	var invalidInputError *sharederrors.ErrInvalidInput
	if errors.As(err, &invalidInputError) && answer != nil {
		t.Errorf("expected no answer with the error, got %#v", answer)
	}
}

// The SDK returns a run's output schema answer through its own StructuredOutput tool. The gate allows that
// tool only for a run that asked for structured output, records the decision, and never asks the decider.
func TestGateAllowsStructuredOutputOnlyForRunsWithAnOutputSchema(t *testing.T) {
	structuredOutputParams := sidecarCoreGateParams(sidecarCoreTestRunID, "build", "builder", "StructuredOutput", `{"verdict":"allow"}`)
	testCases := []struct {
		name          string
		outputSchema  json.RawMessage
		resultJSON    string
		expectAllow   bool
		expectedRule  string
		expectedEvent string
	}{
		{
			name:          "run with an output schema",
			outputSchema:  json.RawMessage(`{"type":"object"}`),
			resultJSON:    `{"session_id":"sess-1","final_text":"","structured_output_json":{"verdict":"allow"},"usage":{"model":"claude-opus-5-5","input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.01},"stop_reason":"completed"}`,
			expectAllow:   true,
			expectedRule:  sharedmodels.RuleStructuredOutput,
			expectedEvent: "allow",
		},
		{
			name:          "run without an output schema",
			resultJSON:    sidecarCoreDefaultResultJSON,
			expectedRule:  sharedmodels.RuleToolNotAllowed,
			expectedEvent: "deny",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{sidecarCoreGateStep(structuredOutputParams)}, resultJSON: testCase.resultJSON}
			request := sidecarCoreGateRequestForRun()
			request.OutputSchemaJSON = testCase.outputSchema
			sink := &sidecarCoreRecordingSink{}

			_, err := fixture.adapter.Run(context.Background(), request, sink)

			if err != nil {
				t.Fatalf("expected the run to finish, got %v", err)
			}
			decision := sidecarCoreDecisionOf(t, sidecarCoreOnlyAnswer(t, fixture.client))
			if decision.Allow != testCase.expectAllow || decision.Capture || decision.Rule != testCase.expectedRule {
				t.Errorf("expected allow %v with rule %s, got %+v", testCase.expectAllow, testCase.expectedRule, decision)
			}
			if len(fixture.decider.recordedRequests()) != 0 {
				t.Errorf("expected the decider not to be asked, got %d requests", len(fixture.decider.recordedRequests()))
			}
			decisionEvents := sidecarCoreGateDecisionEvents(t, sink.recordedEvents())
			if len(decisionEvents) != 1 || decisionEvents[0].Decision != testCase.expectedEvent || decisionEvents[0].ToolName != "StructuredOutput" {
				t.Errorf("expected one %s gate_decision event for StructuredOutput, got %+v", testCase.expectedEvent, decisionEvents)
			}
		})
	}
}
