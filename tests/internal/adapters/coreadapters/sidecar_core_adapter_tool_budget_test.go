package coreadapters_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// TestGateAsksTheRunsToolBudgetAndEmitsToolLimit checks the sidecar callback asks the budget before an allow,
// answers a repeat from the saved result and emits the tool_limit event when the limit is reached.
func TestGateAsksTheRunsToolBudgetAndEmitsToolLimit(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.decider.decisions = []sharedmodels.ToolCallDecision{{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: "gate allows"}}
	budget := shared.NewToolBudget(shared.ToolBudgetOptions{
		Role: "researcher", Question: "How does CrewAI return used tokens?",
		MaxWebCalls: 2, MaxCallsByTool: map[string]int{"search_web": 2, "read_page": 3},
	})
	request := sidecarCoreGateRequestForRun()
	request.ProfileName = "researcher"
	request.AllowedTools = []string{"WebFetch", "WebSearch"}
	request.RunID = sidecarCoreTestRunID
	request.ToolBudget = budget
	input := `{"url":"https://docs.example/a","prompt":"read"}`
	firstGate := `{"run_id":"` + sidecarCoreTestRunID + `","phase":"research","profile_name":"researcher","tool_name":"WebFetch","input_json":` + input + `}`
	secondGate := firstGate
	thirdGate := `{"run_id":"` + sidecarCoreTestRunID + `","phase":"research","profile_name":"researcher","tool_name":"WebSearch","input_json":{"query":"crewai tokens"}}`
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps: []sidecarCoreFakeStep{
			sidecarCoreGateStep(firstGate),
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "tool_call", `{"tool_use_id":"t1","tool_name":"WebFetch","input":`+input+`}`),
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "tool_result", `{"tool_use_id":"t1","is_error":false,"text":"saved CrewAI tokens page"}`),
			sidecarCoreGateStep(secondGate),
			sidecarCoreGateStep(thirdGate),
		},
		resultJSON: sidecarCoreDefaultResultJSON,
	}
	sink := &sidecarCoreRecordingSink{}

	_, err := fixture.adapter.Run(context.Background(), request, sink)

	if err != nil {
		t.Fatalf("expected the run to finish, got %v", err)
	}
	answers := fixture.client.recordedAnswers()
	if len(answers) != 3 {
		t.Fatalf("expected three gate answers, got %d", len(answers))
	}
	first := sidecarCoreDecisionOf(t, answers[0])
	if !first.Allow || !strings.Contains(first.Reason, "gate allows") {
		t.Errorf("expected the first call allowed, got %+v", first)
	}
	second := sidecarCoreDecisionOf(t, answers[1])
	if second.Allow || second.Rule != sharedmodels.RuleToolBudgetRepeat || !strings.Contains(second.Reason, "You already have this.") ||
		!strings.Contains(second.Reason, "saved CrewAI tokens page") {
		t.Errorf("expected the repeat answered from the saved result, got %+v", second)
	}
	third := sidecarCoreDecisionOf(t, answers[2])
	if third.Allow || third.Reason != shared.ToolBudgetLastTurnPrompt {
		t.Errorf("expected the third call refused at the limit, got %+v", third)
	}
	limitEvents := 0
	for _, event := range sink.recordedEvents() {
		if event.Type != eventadapters.EventTypeToolLimit {
			continue
		}
		var notice types.ToolLimitData
		if err := json.Unmarshal(event.Data, &notice); err != nil {
			t.Fatalf("tool_limit data does not decode: %v", err)
		}
		if notice.Role != "researcher" || notice.Count != 2 || notice.Reason == "" || notice.Tool == "" {
			t.Errorf("expected a complete tool_limit event, got %+v", notice)
		}
		limitEvents++
	}
	if limitEvents == 0 {
		t.Errorf("expected a tool_limit event")
	}
}
