package coreadapters_test

import (
	"context"
	"encoding/json"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// T3: the sidecar's mcp__forge__read_page name is normalized for the gate and tool.call runs the in-process
// executor only for an allowed tool of the active run.
func TestSlice28CustomToolGateAndToolCallUseTheRunsExecutor(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.decider.decisions = []sharedmodels.ToolCallDecision{{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: "gate allows"}}
	request := sidecarCoreGateRequestForRun()
	request.AllowedTools = []string{"read_page"}
	request.RunID = sidecarCoreTestRunID
	executedInput := ""
	request.ToolExecutor = func(_ context.Context, toolName string, inputJSON json.RawMessage) (string, error) {
		if toolName != "read_page" {
			t.Errorf("expected normalized tool read_page, got %q", toolName)
		}
		executedInput = string(inputJSON)
		return "1. CrewAI returns used tokens in token_usage.", nil
	}
	gateParams := `{"run_id":"` + sidecarCoreTestRunID + `","phase":"build","profile_name":"builder","tool_name":"mcp__forge__read_page","input_json":{"url":"https://docs.crewai.com/tokens","question":"used tokens"}}`
	toolCallParams := `{"run_id":"` + sidecarCoreTestRunID + `","tool_name":"mcp__forge__read_page","input_json":{"url":"https://docs.crewai.com/tokens","question":"used tokens"}}`
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps: []sidecarCoreFakeStep{
			sidecarCoreGateStep(gateParams),
			{requestMethod: "tool.call", requestParams: toolCallParams},
		},
		resultJSON: sidecarCoreDefaultResultJSON,
	}
	sink := &sidecarCoreRecordingSink{}

	if _, err := fixture.adapter.Run(context.Background(), request, sink); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	requests := fixture.decider.recordedRequests()
	if len(requests) != 1 || requests[0].ToolName != "read_page" {
		t.Errorf("expected the gate to ask about read_page, got %+v", requests)
	}
	answers := fixture.client.recordedAnswers()
	if len(answers) != 2 {
		t.Fatalf("expected gate and tool answers, got %d", len(answers))
	}
	if decision := sidecarCoreDecisionOf(t, answers[0]); !decision.Allow {
		t.Errorf("expected the custom tool gate call allowed, got %+v", decision)
	}
	encoded, err := json.Marshal(answers[1].answer)
	if err != nil {
		t.Fatalf("could not marshal tool answer: %v", err)
	}
	if answers[1].err != nil || !containsText(string(encoded), "CrewAI returns used tokens") {
		t.Errorf("expected tool.call to return the executor text, got %s err=%v", encoded, answers[1].err)
	}
	if containsText(executedInput, "mcp__forge__") || !containsText(executedInput, "docs.crewai.com") {
		t.Errorf("expected the raw tool input passed to the executor, got %q", executedInput)
	}
	_ = types.ToolCallData{}
}

func containsText(text string, wanted string) bool {
	for index := 0; index+len(wanted) <= len(text); index++ {
		if text[index:index+len(wanted)] == wanted {
			return true
		}
	}
	return false
}
