package coreadapters_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
)

// TestGateAllowsFirstCallWhenToolCallEventComesBeforeGateRequest reproduces the real host order: the tool_call
// event first, then the gate request for the same call. The first call must be allowed and a later repeat
// must be answered from the saved result.
func TestGateAllowsFirstCallWhenToolCallEventComesBeforeGateRequest(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.decider.decisions = []sharedmodels.ToolCallDecision{{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: "gate allows"}}
	request := sidecarCoreGateRequestForRun()
	request.ProfileName = "researcher"
	request.AllowedTools = []string{"WebFetch"}
	request.RunID = sidecarCoreTestRunID
	request.ToolBudget = shared.NewToolBudget(shared.ToolBudgetOptions{
		Role: "researcher", Question: "How does CrewAI return used tokens?",
		MaxWebCalls: 3, MaxCallsByTool: map[string]int{"read_page": 3},
	})
	input := `{"url":"https://docs.example/a","prompt":"read"}`
	gate := `{"run_id":"` + sidecarCoreTestRunID + `","phase":"research","profile_name":"researcher","tool_name":"WebFetch","input_json":` + input + `}`
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{
		steps: []sidecarCoreFakeStep{
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "tool_call", `{"tool_use_id":"t1","tool_name":"WebFetch","input":`+input+`}`),
			sidecarCoreGateStep(gate),
			sidecarCoreNotifyStep(sidecarCoreTestRunID, "tool_result", `{"tool_use_id":"t1","is_error":false,"text":"saved CrewAI tokens page"}`),
			sidecarCoreGateStep(gate),
		},
		resultJSON: sidecarCoreDefaultResultJSON,
	}

	_, err := fixture.adapter.Run(context.Background(), request, &sidecarCoreRecordingSink{})

	if err != nil {
		t.Fatalf("expected the run to finish, got %v", err)
	}
	answers := fixture.client.recordedAnswers()
	if len(answers) != 2 {
		t.Fatalf("expected two gate answers, got %d", len(answers))
	}
	if first := sidecarCoreDecisionOf(t, answers[0]); !first.Allow {
		t.Errorf("expected the first call allowed, got %+v", first)
	}
	second := sidecarCoreDecisionOf(t, answers[1])
	if second.Allow || !strings.Contains(second.Reason, "saved CrewAI tokens page") {
		t.Errorf("expected the repeat with the saved text, got %+v", second)
	}
}
