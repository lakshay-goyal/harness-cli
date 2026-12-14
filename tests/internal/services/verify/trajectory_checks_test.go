package verify_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// trajectoryTestRunID is the run id used by the pure-check tests.
const trajectoryTestRunID = "agent-eval-0123456789ab-researcher-case1"

// trajectoryTestEvent builds one S07 event of a run. data is encoded as JSON.
func trajectoryTestEvent(t *testing.T, runID string, eventType string, data any) eventadapters.Event {
	t.Helper()

	encodedData, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("could not encode event data: %v", err)
	}
	return eventadapters.Event{RunID: runID, Type: eventType, Data: encodedData, SchemaVersion: eventadapters.CurrentEventSchemaVersion}
}

// trajectoryTestRawEvent builds an event whose data is the given raw text, valid JSON or not.
func trajectoryTestRawEvent(runID string, eventType string, rawData string) eventadapters.Event {
	return eventadapters.Event{RunID: runID, Type: eventType, Data: json.RawMessage(rawData), SchemaVersion: eventadapters.CurrentEventSchemaVersion}
}

// trajectoryTestCallStep is one tool_call step.
func trajectoryTestCallStep(index int, toolUseID string, toolName string, input string) verify.TrajectoryStep {
	return verify.TrajectoryStep{
		Index:     index,
		Kind:      verify.TrajectoryStepToolCall,
		ToolUseID: toolUseID,
		ToolName:  toolName,
		Input:     json.RawMessage(input),
	}
}

// trajectoryTestResultStep is one tool_result step.
func trajectoryTestResultStep(index int, toolUseID string, isError bool, text string) verify.TrajectoryStep {
	return verify.TrajectoryStep{
		Index:     index,
		Kind:      verify.TrajectoryStepToolResult,
		ToolUseID: toolUseID,
		IsError:   isError,
		Text:      text,
	}
}

// trajectoryTestDistinctCalls builds a trajectory of callCount different WebSearch calls,
// each followed by its result. Call number n has step index 2n-1 and its result 2n.
func trajectoryTestDistinctCalls(runID string, callCount int) verify.AgentTrajectory {
	steps := []verify.TrajectoryStep{}
	for callNumber := 1; callNumber <= callCount; callNumber++ {
		toolUseID := fmt.Sprintf("tu%d", callNumber)
		input := fmt.Sprintf(`{"query":"company %d"}`, callNumber)
		steps = append(steps,
			trajectoryTestCallStep(2*callNumber-1, toolUseID, "WebSearch", input),
			trajectoryTestResultStep(2*callNumber, toolUseID, false, "ok"))
	}
	return verify.AgentTrajectory{RunID: runID, CaseID: "case1", Steps: steps, StopReason: "completed"}
}

// trajectoryTestFailureMessages returns the messages of the failures, for readable errors.
func trajectoryTestFailureMessages(failures []sharedmodels.CheckFailure) []string {
	messages := []string{}
	for _, failure := range failures {
		messages = append(messages, failure.Message)
	}
	return messages
}

// T01 (R05, E06, E07): events of one run become steps in order; other run and other types are ignored.
func TestTrajectoryFromEventsKeepsOneRunsStepsInOrder(t *testing.T) {
	runID := "agent-eval-aaaaaaaaaaaa-researcher-case1"
	otherRunID := "agent-eval-bbbbbbbbbbbb-researcher-case2"
	events := []eventadapters.Event{
		trajectoryTestEvent(t, runID, eventadapters.EventTypeRunStarted, eventadapters.RunStartedData{ProfileName: "p"}),
		trajectoryTestEvent(t, runID, eventadapters.EventTypeToolCall, eventadapters.ToolCallData{ToolUseID: "tu1", ToolName: "WebSearch", Input: json.RawMessage(`{"q":"a"}`)}),
		trajectoryTestEvent(t, otherRunID, eventadapters.EventTypeToolCall, eventadapters.ToolCallData{ToolUseID: "other1", ToolName: "WebFetch", Input: json.RawMessage(`{}`)}),
		trajectoryTestEvent(t, runID, eventadapters.EventTypeToolResult, eventadapters.ToolResultData{ToolUseID: "tu1", IsError: true, Text: "boom"}),
		trajectoryTestRawEvent(runID, eventadapters.EventTypeOutcomeCheck, `"not an object"`),
		trajectoryTestEvent(t, runID, eventadapters.EventTypeAssistantText, eventadapters.AssistantTextData{Text: "first"}),
		trajectoryTestEvent(t, otherRunID, eventadapters.EventTypeRunFinished, eventadapters.RunFinishedData{StopReason: "aborted"}),
		trajectoryTestEvent(t, runID, eventadapters.EventTypeAssistantText, eventadapters.AssistantTextData{Text: "Done!"}),
		trajectoryTestEvent(t, runID, eventadapters.EventTypeRunFinished, eventadapters.RunFinishedData{StopReason: "max_turns"}),
		trajectoryTestEvent(t, runID, eventadapters.EventTypeRunFinished, eventadapters.RunFinishedData{StopReason: "completed"}),
		trajectoryTestEvent(t, runID, eventadapters.EventTypeError, eventadapters.ErrorData{Message: "first problem"}),
		trajectoryTestEvent(t, runID, eventadapters.EventTypeError, eventadapters.ErrorData{Message: "second problem"}),
	}

	trajectory, err := verify.TrajectoryFromEvents(runID, "case1", events)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	expectedKinds := []string{verify.TrajectoryStepToolCall, verify.TrajectoryStepToolResult, verify.TrajectoryStepAssistantText, verify.TrajectoryStepAssistantText}
	if len(trajectory.Steps) != len(expectedKinds) {
		t.Fatalf("expected %d steps, got %d: %+v", len(expectedKinds), len(trajectory.Steps), trajectory.Steps)
	}
	for position, expectedKind := range expectedKinds {
		step := trajectory.Steps[position]
		if step.Kind != expectedKind || step.Index != position+1 {
			t.Errorf("step %d: expected kind %q index %d, got kind %q index %d", position, expectedKind, position+1, step.Kind, step.Index)
		}
	}
	if trajectory.Steps[0].ToolName != "WebSearch" || trajectory.Steps[0].ToolUseID != "tu1" {
		t.Errorf("tool call fields were not kept: %+v", trajectory.Steps[0])
	}
	if !trajectory.Steps[1].IsError || trajectory.Steps[1].Text != "boom" {
		t.Errorf("tool result fields were not kept: %+v", trajectory.Steps[1])
	}
	if trajectory.RunID != runID || trajectory.CaseID != "case1" {
		t.Errorf("expected run and case ids to be kept, got %q and %q", trajectory.RunID, trajectory.CaseID)
	}
	if trajectory.StopReason != "completed" {
		t.Errorf("expected the last run_finished to win, got %q", trajectory.StopReason)
	}
	if trajectory.FinalText != "Done!" {
		t.Errorf("expected the last assistant_text to win, got %q", trajectory.FinalText)
	}
	if trajectory.InfraReason != "first problem" {
		t.Errorf("expected the first error to win, got %q", trajectory.InfraReason)
	}
	if trajectory.Outcome.Checked || len(trajectory.Outcome.Checks) != 0 {
		t.Errorf("expected a zero outcome, got %+v", trajectory.Outcome)
	}
}

// T01 (R05, E07): a kept event whose data does not decode returns ErrTrajectoryMalformed with run and position.
func TestTrajectoryFromEventsRejectsMalformedKeptEvents(t *testing.T) {
	runID := "agent-eval-aaaaaaaaaaaa-researcher-case1"
	malformedDataValues := []string{`"x"`, `null`, `[1,2]`, ``}

	for _, malformedData := range malformedDataValues {
		t.Run("tool_call data "+malformedData, func(t *testing.T) {
			events := []eventadapters.Event{
				trajectoryTestEvent(t, "other-run", eventadapters.EventTypeAssistantText, eventadapters.AssistantTextData{Text: "x"}),
				trajectoryTestEvent(t, runID, eventadapters.EventTypeAssistantText, eventadapters.AssistantTextData{Text: "ok"}),
				trajectoryTestRawEvent(runID, eventadapters.EventTypeToolCall, malformedData),
			}

			_, err := verify.TrajectoryFromEvents(runID, "case1", events)

			var malformedError *verifyerrors.ErrTrajectoryMalformed
			if !errors.As(err, &malformedError) {
				t.Fatalf("expected ErrTrajectoryMalformed, got %v", err)
			}
			if malformedError.RunID != runID {
				t.Errorf("expected run id %q, got %q", runID, malformedError.RunID)
			}
			// Position is the 1-based place of the event in the events slice (decision D?? of the tdd stage).
			if malformedError.Position != 3 {
				t.Errorf("expected position 3, got %d", malformedError.Position)
			}
			if !strings.Contains(err.Error(), runID) {
				t.Errorf("expected the message to name the run, got %q", err.Error())
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T22 (R05, E17, E19): no run_finished leaves the stop reason empty; malformed data of an ignored type is no error.
func TestTrajectoryFromEventsWithoutRunFinishedAndIgnoredMalformedData(t *testing.T) {
	runID := "agent-eval-aaaaaaaaaaaa-researcher-case1"
	events := []eventadapters.Event{
		trajectoryTestRawEvent(runID, eventadapters.EventTypeUsage, `"garbage"`),
		trajectoryTestRawEvent(runID, eventadapters.EventTypeGateDecision, `null`),
		trajectoryTestRawEvent(runID, eventadapters.EventTypePhaseChanged, `[]`),
	}

	trajectory, err := verify.TrajectoryFromEvents(runID, "case1", events)
	if err != nil {
		t.Fatalf("ignored event types must never be decoded, got %v", err)
	}
	if trajectory.StopReason != "" {
		t.Errorf("expected an empty stop reason, got %q", trajectory.StopReason)
	}
	if len(trajectory.Steps) != 0 {
		t.Errorf("expected no steps, got %d", len(trajectory.Steps))
	}

	emptyTrajectory, err := verify.TrajectoryFromEvents(runID, "case1", nil)
	if err != nil || len(emptyTrajectory.Steps) != 0 {
		t.Errorf("expected an empty trajectory without error, got %+v and %v", emptyTrajectory, err)
	}
}

// T02 (R07, E08): each call outside the allowlist fails with the documented message; names are exact.
func TestCheckToolAllowlistFlagsEachCallOutsideTheAllowlist(t *testing.T) {
	trajectory := verify.AgentTrajectory{
		RunID: trajectoryTestRunID,
		Steps: []verify.TrajectoryStep{
			trajectoryTestCallStep(1, "a", "WebSearch", `{}`),
			trajectoryTestCallStep(2, "b", "websearch", `{}`),
			trajectoryTestCallStep(3, "c", "Bash", `{}`),
			trajectoryTestResultStep(4, "c", false, "Bash"),
		},
	}

	failures := verify.CheckToolAllowlist(trajectory, []string{"WebSearch", "WebFetch"})

	if len(failures) != 2 {
		t.Fatalf("expected 2 failures, got %v", trajectoryTestFailureMessages(failures))
	}
	expectedFirst := fmt.Sprintf(`run %s step 2: tool "websearch" is not in the allowlist`, trajectoryTestRunID)
	if failures[0].Assertion != "tool_allowlist" || failures[0].Message != expectedFirst {
		t.Errorf("expected %q with assertion tool_allowlist, got %+v", expectedFirst, failures[0])
	}
	expectedSecond := fmt.Sprintf(`run %s step 3: tool "Bash" is not in the allowlist`, trajectoryTestRunID)
	if failures[1].Message != expectedSecond {
		t.Errorf("expected %q, got %q", expectedSecond, failures[1].Message)
	}
}

// T31 (R07, E20, E22, E41): an empty allowlist fails every call; odd tool names are printed with %q.
func TestCheckToolAllowlistEmptyListAndOddToolNames(t *testing.T) {
	trajectory := verify.AgentTrajectory{
		RunID: trajectoryTestRunID,
		Steps: []verify.TrajectoryStep{
			trajectoryTestCallStep(1, "a", "Web\nSearch", `{}`),
			trajectoryTestCallStep(2, "b", "", `{}`),
			trajectoryTestCallStep(3, "c", "WebSearch ", `{}`),
		},
	}

	failures := verify.CheckToolAllowlist(trajectory, nil)
	if len(failures) != 3 {
		t.Fatalf("expected every call to fail an empty allowlist, got %v", trajectoryTestFailureMessages(failures))
	}
	if strings.Contains(failures[0].Message, "\n") {
		t.Errorf("a tool name with a newline must be printed with %%q, got %q", failures[0].Message)
	}
	if !strings.Contains(failures[0].Message, `"Web\nSearch"`) {
		t.Errorf("expected the quoted name, got %q", failures[0].Message)
	}

	failures = verify.CheckToolAllowlist(trajectory, []string{"WebSearch"})
	if len(failures) != 3 {
		t.Errorf("an empty name and a name with a trailing space are outside the allowlist, got %v", trajectoryTestFailureMessages(failures))
	}
}

// T03 (R08, E09, E10): over the cap, max_turns and budget fail; exactly the cap passes.
func TestCheckStepCapFailsOverCapMaxTurnsAndBudget(t *testing.T) {
	testCases := []struct {
		name               string
		callCount          int
		stopReason         string
		stepCap            int
		expectedAssertions []string
	}{
		{name: "exactly the cap passes", callCount: 10, stopReason: "completed", stepCap: 10},
		{name: "one over the cap fails", callCount: 11, stopReason: "completed", stepCap: 10, expectedAssertions: []string{"step_cap"}},
		{name: "max_turns with few calls fails", callCount: 3, stopReason: "max_turns", stepCap: 10, expectedAssertions: []string{"step_cap"}},
		{name: "budget fails with step_budget", callCount: 3, stopReason: "budget", stepCap: 10, expectedAssertions: []string{"step_budget"}},
		{name: "max_turns and over the cap is one failure", callCount: 12, stopReason: "max_turns", stepCap: 10, expectedAssertions: []string{"step_cap"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			trajectory := trajectoryTestDistinctCalls(trajectoryTestRunID, testCase.callCount)
			trajectory.StopReason = testCase.stopReason

			failures := verify.CheckStepCap(trajectory, testCase.stepCap)

			if len(failures) != len(testCase.expectedAssertions) {
				t.Fatalf("expected %d failures, got %v", len(testCase.expectedAssertions), trajectoryTestFailureMessages(failures))
			}
			for position, expectedAssertion := range testCase.expectedAssertions {
				if failures[position].Assertion != expectedAssertion {
					t.Errorf("expected assertion %q, got %q", expectedAssertion, failures[position].Assertion)
				}
				if !strings.Contains(failures[position].Message, trajectoryTestRunID) {
					t.Errorf("expected the message to name the run, got %q", failures[position].Message)
				}
			}
		})
	}
}

// T03 (R08): the over-cap message has the documented wording.
func TestCheckStepCapMessageNamesCountAndCap(t *testing.T) {
	trajectory := trajectoryTestDistinctCalls(trajectoryTestRunID, 12)

	failures := verify.CheckStepCap(trajectory, 10)

	expectedMessage := fmt.Sprintf("run %s: 12 tool calls exceed step_cap 10", trajectoryTestRunID)
	if len(failures) != 1 || failures[0].Message != expectedMessage {
		t.Errorf("expected %q, got %v", expectedMessage, trajectoryTestFailureMessages(failures))
	}
}

// T23 (R08, E23): a step_cap of 0 (unset) means no call-count cap; max_turns still fails.
func TestCheckStepCapZeroMeansNoCallCountCap(t *testing.T) {
	trajectory := trajectoryTestDistinctCalls(trajectoryTestRunID, 30)
	if failures := verify.CheckStepCap(trajectory, 0); len(failures) != 0 {
		t.Errorf("an unset step_cap must not fail a completed run, got %v", trajectoryTestFailureMessages(failures))
	}

	trajectory.StopReason = "max_turns"
	if failures := verify.CheckStepCap(trajectory, 0); len(failures) != 1 {
		t.Errorf("max_turns must still fail, got %v", trajectoryTestFailureMessages(failures))
	}
}

// T04 (R09, E11, E12): the third identical call fails; retries after an error result are not counted.
func TestCheckRepeatedToolCallsFailsTheThirdIdenticalCall(t *testing.T) {
	testCases := []struct {
		name            string
		steps           []verify.TrajectoryStep
		expectedFailure bool
	}{
		{
			name: "same tool and input twice is fine",
			steps: []verify.TrajectoryStep{
				trajectoryTestCallStep(1, "a", "WebSearch", `{"q":"a"}`),
				trajectoryTestCallStep(3, "b", "WebSearch", `{"q":"a"}`),
			},
		},
		{
			name: "third identical call fails even when key order and spaces differ",
			steps: []verify.TrajectoryStep{
				trajectoryTestCallStep(1, "a", "WebSearch", `{"q":"a","n":1}`),
				trajectoryTestCallStep(3, "b", "WebSearch", `{"n":1, "q":"a"}`),
				trajectoryTestCallStep(5, "c", "WebSearch", `{ "q": "a", "n": 1 }`),
			},
			expectedFailure: true,
		},
		{
			name: "a different input is not counted",
			steps: []verify.TrajectoryStep{
				trajectoryTestCallStep(1, "a", "WebSearch", `{"q":"a"}`),
				trajectoryTestCallStep(3, "b", "WebSearch", `{"q":"b"}`),
				trajectoryTestCallStep(5, "c", "WebSearch", `{"q":"a"}`),
			},
		},
		{
			name: "a different tool with the same input is not counted",
			steps: []verify.TrajectoryStep{
				trajectoryTestCallStep(1, "a", "WebSearch", `{"q":"a"}`),
				trajectoryTestCallStep(3, "b", "WebFetch", `{"q":"a"}`),
				trajectoryTestCallStep(5, "c", "WebSearch", `{"q":"a"}`),
			},
		},
		{
			name: "retries after an error result are not counted",
			steps: []verify.TrajectoryStep{
				trajectoryTestCallStep(1, "a", "WebSearch", `{"q":"a"}`),
				trajectoryTestResultStep(2, "a", true, "boom"),
				trajectoryTestCallStep(3, "b", "WebSearch", `{"q":"a"}`),
				trajectoryTestResultStep(4, "b", true, "boom"),
				trajectoryTestCallStep(5, "c", "WebSearch", `{"q":"a"}`),
				trajectoryTestResultStep(6, "c", true, "boom"),
			},
		},
		{
			name: "only the second call had an error result",
			steps: []verify.TrajectoryStep{
				trajectoryTestCallStep(1, "a", "WebSearch", `{"q":"a"}`),
				trajectoryTestResultStep(2, "a", false, "ok"),
				trajectoryTestCallStep(3, "b", "WebSearch", `{"q":"a"}`),
				trajectoryTestResultStep(4, "b", true, "boom"),
				trajectoryTestCallStep(5, "c", "WebSearch", `{"q":"a"}`),
				trajectoryTestResultStep(6, "c", false, "ok"),
			},
		},
		{
			name: "third counted call after one error retry fails",
			steps: []verify.TrajectoryStep{
				trajectoryTestCallStep(1, "a", "WebSearch", `{"q":"a"}`),
				trajectoryTestResultStep(2, "a", true, "boom"),
				trajectoryTestCallStep(3, "b", "WebSearch", `{"q":"a"}`),
				trajectoryTestResultStep(4, "b", false, "ok"),
				trajectoryTestCallStep(5, "c", "WebSearch", `{"q":"a"}`),
				trajectoryTestResultStep(6, "c", false, "ok"),
				trajectoryTestCallStep(7, "d", "WebSearch", `{"q":"a"}`),
				trajectoryTestResultStep(8, "d", false, "ok"),
			},
			expectedFailure: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			trajectory := verify.AgentTrajectory{RunID: trajectoryTestRunID, Steps: testCase.steps}

			failures := verify.CheckRepeatedToolCalls(trajectory)

			if testCase.expectedFailure != (len(failures) > 0) {
				t.Fatalf("expected failure=%v, got %v", testCase.expectedFailure, trajectoryTestFailureMessages(failures))
			}
			if testCase.expectedFailure {
				if failures[0].Assertion != "repeated_call" {
					t.Errorf("expected assertion repeated_call, got %q", failures[0].Assertion)
				}
				message := failures[0].Message
				if !strings.Contains(message, trajectoryTestRunID) || !strings.Contains(message, "WebSearch") || !strings.Contains(message, "3 times") {
					t.Errorf("message must name run, tool and count, got %q", message)
				}
			}
		})
	}
}

// T24 (R09, E27): one failure per key, not one per extra call; two keys give two failures.
func TestCheckRepeatedToolCallsGivesOneFailurePerKey(t *testing.T) {
	steps := []verify.TrajectoryStep{}
	for callNumber := 1; callNumber <= 5; callNumber++ {
		steps = append(steps, trajectoryTestCallStep(callNumber, fmt.Sprintf("a%d", callNumber), "WebSearch", `{"q":"a"}`))
	}
	for callNumber := 1; callNumber <= 3; callNumber++ {
		steps = append(steps, trajectoryTestCallStep(10+callNumber, fmt.Sprintf("b%d", callNumber), "WebFetch", `{"url":"u"}`))
	}

	failures := verify.CheckRepeatedToolCalls(verify.AgentTrajectory{RunID: trajectoryTestRunID, Steps: steps})

	if len(failures) != 2 {
		t.Errorf("expected one failure per repeated key, got %v", trajectoryTestFailureMessages(failures))
	}
}

// T04, T24 (R09, E11, E26): canonical input sorts keys, drops spaces, and never panics on non-JSON.
func TestCanonicalToolInputSortsKeysAndKeepsNonJSONAsText(t *testing.T) {
	testCases := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "keys are sorted", input: `{"q":"a","n":1}`, expected: `{"n":1,"q":"a"}`},
		{name: "spaces are dropped", input: `{ "n": 1,  "q": "a" }`, expected: `{"n":1,"q":"a"}`},
		{name: "nested keys are sorted", input: `{"b":{"y":1,"x":2},"a":[1, 2]}`, expected: `{"a":[1,2],"b":{"x":2,"y":1}}`},
		{name: "non-JSON is used as raw text", input: `not json {`, expected: `not json {`},
		{name: "null stays null", input: `null`, expected: `null`},
		{name: "empty input is empty", input: ``, expected: ``},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actual := verify.CanonicalToolInput(json.RawMessage(testCase.input))
			if actual != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, actual)
			}
		})
	}
}

// T05 (R10, E13, E14): the outcome comes only from the final-state checks.
func TestCheckOutcomeUsesOnlyTheFinalStateChecks(t *testing.T) {
	testCases := []struct {
		name               string
		trajectory         verify.AgentTrajectory
		expectedStatus     sharedmodels.CheckStatus
		expectedMessageHas []string
		messageMustNotHave string
	}{
		{
			name:               "not checked is unknown even when the agent says done",
			trajectory:         verify.AgentTrajectory{RunID: trajectoryTestRunID, StopReason: "completed", FinalText: "Done!"},
			expectedStatus:     sharedmodels.CheckStatusUnknown,
			expectedMessageHas: []string{"no final state check"},
		},
		{
			name: "checked and all passed",
			trajectory: verify.AgentTrajectory{RunID: trajectoryTestRunID, StopReason: "completed", FinalText: "Done!", Outcome: verify.TrajectoryOutcome{
				Checked: true, Checks: []verify.OutcomeCheck{{Assertion: "row_exists", Passed: true}},
			}},
			expectedStatus: sharedmodels.CheckStatusPass,
		},
		{
			name: "a failed check fails and mentions the agent's claim when completed",
			trajectory: verify.AgentTrajectory{RunID: trajectoryTestRunID, StopReason: "completed", FinalText: "Done!", Outcome: verify.TrajectoryOutcome{
				Checked: true, Checks: []verify.OutcomeCheck{{Assertion: "row_exists", Passed: false, Message: "tracker row missing"}},
			}},
			expectedStatus:     sharedmodels.CheckStatusFail,
			expectedMessageHas: []string{trajectoryTestRunID, "tracker row missing", "the agent reported completion"},
		},
		{
			name: "a failed check without completion does not mention the claim",
			trajectory: verify.AgentTrajectory{RunID: trajectoryTestRunID, StopReason: "max_turns", FinalText: "Done!", Outcome: verify.TrajectoryOutcome{
				Checked: true, Checks: []verify.OutcomeCheck{{Assertion: "row_exists", Passed: false, Message: "tracker row missing"}},
			}},
			expectedStatus:     sharedmodels.CheckStatusFail,
			expectedMessageHas: []string{"tracker row missing"},
			messageMustNotHave: "the agent reported completion",
		},
		{
			name: "checked with zero checks is unknown, never pass",
			trajectory: verify.AgentTrajectory{RunID: trajectoryTestRunID, StopReason: "completed", FinalText: "Done!", Outcome: verify.TrajectoryOutcome{
				Checked: true,
			}},
			expectedStatus: sharedmodels.CheckStatusUnknown,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			status, failures := verify.CheckOutcome(testCase.trajectory)

			if status != testCase.expectedStatus {
				t.Fatalf("expected status %q, got %q", testCase.expectedStatus, status)
			}
			if status == sharedmodels.CheckStatusPass {
				if len(failures) != 0 {
					t.Errorf("a pass has no failures, got %v", failures)
				}
				return
			}
			if len(testCase.expectedMessageHas) > 0 && len(failures) == 0 {
				t.Fatalf("expected an outcome failure")
			}
			for _, failure := range failures {
				if failure.Assertion != "outcome" {
					t.Errorf("expected assertion outcome, got %q", failure.Assertion)
				}
			}
			for _, wanted := range testCase.expectedMessageHas {
				if !strings.Contains(failures[0].Message, wanted) {
					t.Errorf("expected message to contain %q, got %q", wanted, failures[0].Message)
				}
			}
			if testCase.messageMustNotHave != "" && strings.Contains(failures[0].Message, testCase.messageMustNotHave) {
				t.Errorf("message must not contain %q, got %q", testCase.messageMustNotHave, failures[0].Message)
			}
		})
	}
}

// trajectoryTestSpecWithAgentNode returns an x-posting-like spec with one agent node, and its intent.
func trajectoryTestSpecWithAgentNode() (*designmodels.WorkflowSpec, designmodels.SpecNode) {
	agentNode := designmodels.SpecNode{
		ID:      "researcher",
		Kind:    designmodels.NodeKindAgent,
		Tools:   []string{"WebSearch", "WebFetch"},
		StepCap: 10,
		Covers:  []string{"SC1"},
		Out:     designmodels.NodeOutput{Schema: "PostRow"},
	}
	spec := &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "x-scheduled-posts",
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"PostRow": {Type: "object", Required: []string{"row_id", "text"}},
		},
		Nodes: []designmodels.SpecNode{agentNode, {ID: "draft", Kind: designmodels.NodeKindLLM}},
	}
	return spec, agentNode
}

// T06 (R11): covered criteria, required fields, then recover_from_error.
func TestSubgoalsForListsCoveredCriteriaRequiredFieldsAndRecovery(t *testing.T) {
	spec, node := trajectoryTestSpecWithAgentNode()
	intent := testutil.NewJobSearchIntent()
	node.Covers = []string{"SC2", "SC9", "SC1"}

	subgoals := verify.SubgoalsFor(node, spec, intent)

	expected := []verify.Subgoal{
		{ID: "SG1", Text: "no job is surfaced twice"},
		{ID: "SG2", Text: "≥80% of surfaced jobs match all hard preferences"},
		{ID: "SG3", Text: "produce the row_id field"},
		{ID: "SG4", Text: "produce the text field"},
		{ID: verify.RecoverFromErrorSubgoal, Text: "retry or work around a failed tool call"},
	}
	if len(subgoals) != len(expected) {
		t.Fatalf("expected %d subgoals, got %+v", len(expected), subgoals)
	}
	for position, expectedSubgoal := range expected {
		if subgoals[position] != expectedSubgoal {
			t.Errorf("subgoal %d: expected %+v, got %+v", position, expectedSubgoal, subgoals[position])
		}
	}
}

// T06 (R11, E18): with no covers and no out schema only recover_from_error is left.
func TestSubgoalsForNodeWithoutCoversOrOutSchemaHasOnlyRecovery(t *testing.T) {
	spec, node := trajectoryTestSpecWithAgentNode()
	node.Covers = nil
	node.Out = designmodels.NodeOutput{}

	subgoals := verify.SubgoalsFor(node, spec, testutil.NewJobSearchIntent())

	if len(subgoals) != 1 || subgoals[0].ID != verify.RecoverFromErrorSubgoal {
		t.Errorf("expected only recover_from_error, got %+v", subgoals)
	}
}

// T33 (R11, E10, E11): repeated covers or required fields give one subgoal each; an unknown schema gives no fields; a criterion-less intent skips covers.
func TestSubgoalsForRemovesDuplicatesAndIgnoresMissingSchemaAndCriteria(t *testing.T) {
	spec, node := trajectoryTestSpecWithAgentNode()
	node.Covers = []string{"SC1", "SC1"}
	spec.Schemas["PostRow"] = designmodels.JSONSchemaSubset{Type: "object", Required: []string{"row_id", "row_id", ""}}

	subgoals := verify.SubgoalsFor(node, spec, testutil.NewJobSearchIntent())

	seenIdentifiers := map[string]bool{}
	for _, subgoal := range subgoals {
		if seenIdentifiers[subgoal.ID] {
			t.Errorf("subgoal id %q appears twice: %+v", subgoal.ID, subgoals)
		}
		seenIdentifiers[subgoal.ID] = true
		if strings.TrimSpace(subgoal.Text) == "" || subgoal.Text == "produce the  field" {
			t.Errorf("subgoal %q has no usable text", subgoal.ID)
		}
	}
	if len(subgoals) != 3 {
		t.Errorf("expected SG1 (SC1), SG2 (row_id) and recovery, got %+v", subgoals)
	}

	node.Out = designmodels.NodeOutput{Schema: "NoSuchSchema"}
	intentWithoutCriteria := testutil.NewJobSearchIntent()
	intentWithoutCriteria.SuccessCriteria = nil
	subgoals = verify.SubgoalsFor(node, spec, intentWithoutCriteria)
	if len(subgoals) != 1 || subgoals[0].ID != verify.RecoverFromErrorSubgoal {
		t.Errorf("expected only recover_from_error, got %+v", subgoals)
	}
}

// T07 (R12, E16, E32): tool calls are split into segments of 20.
func TestSegmentToolCallIndexesSplitsIntoTwenties(t *testing.T) {
	testCases := []struct {
		callCount     int
		expectedSizes []int
	}{
		{callCount: 0, expectedSizes: []int{}},
		{callCount: 1, expectedSizes: []int{1}},
		{callCount: 20, expectedSizes: []int{20}},
		{callCount: 21, expectedSizes: []int{20, 1}},
		{callCount: 40, expectedSizes: []int{20, 20}},
		{callCount: 41, expectedSizes: []int{20, 20, 1}},
	}

	for _, testCase := range testCases {
		t.Run(fmt.Sprintf("%d calls", testCase.callCount), func(t *testing.T) {
			trajectory := trajectoryTestDistinctCalls(trajectoryTestRunID, testCase.callCount)

			segments := verify.SegmentToolCallIndexes(trajectory)

			if len(segments) != len(testCase.expectedSizes) {
				t.Fatalf("expected %d segments, got %d", len(testCase.expectedSizes), len(segments))
			}
			for position, expectedSize := range testCase.expectedSizes {
				if len(segments[position]) != expectedSize {
					t.Errorf("segment %d: expected %d calls, got %d", position, expectedSize, len(segments[position]))
				}
			}
			if testCase.callCount > 0 {
				// Call number n has step index 2n-1: the first segment starts at 1, the second at 41.
				if segments[0][0] != 1 {
					t.Errorf("expected the first segment to start at step index 1, got %d", segments[0][0])
				}
			}
			if testCase.callCount > 20 && segments[1][0] != 41 {
				t.Errorf("expected the second segment to start at step index 41, got %d", segments[1][0])
			}
		})
	}
}
