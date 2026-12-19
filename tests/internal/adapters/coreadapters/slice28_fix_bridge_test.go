package coreadapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Fix major 6: tool.call without a just-granted gate allow is refused; with one it runs and passes the run context.
func TestSlice28FixToolCallRequiresGateAllowAndUsesRunContext(t *testing.T) {
	fixture := newSidecarCoreFixture()
	fixture.decider.decisions = []sharedmodels.ToolCallDecision{{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: "gate allows"}}
	request := sidecarCoreGateRequestForRun()
	request.AllowedTools = []string{"read_page"}
	request.RunID = sidecarCoreTestRunID
	executions := 0
	request.ToolExecutor = func(ctx context.Context, toolName string, inputJSON json.RawMessage) (string, error) {
		executions++
		if ctx == nil || ctx.Err() != nil {
			return "", errors.New("no live context")
		}
		return "1. page text", nil
	}
	toolInput := `{"url":"https://docs.crewai.com/tokens","question":"tokens"}`
	toolCall := `{"run_id":"` + sidecarCoreTestRunID + `","tool_name":"read_page","input_json":` + toolInput + `}`
	gateGate := `{"run_id":"` + sidecarCoreTestRunID + `","phase":"build","profile_name":"builder","tool_name":"mcp__forge__read_page","input_json":` + `{"url":"https://docs.crewai.com/tokens","question":"tokens"}` + `}`
	fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{
		{requestMethod: "tool.call", requestParams: toolCall},
		sidecarCoreGateStep(gateGate),
		{requestMethod: "tool.call", requestParams: toolCall},
	}, resultJSON: sidecarCoreDefaultResultJSON}
	if _, err := fixture.adapter.Run(context.Background(), request, &sidecarCoreRecordingSink{}); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	answers := fixture.client.recordedAnswers()
	if len(answers) != 3 {
		t.Fatalf("expected 3 answers, got %d", len(answers))
	}
	if answers[0].err == nil || !strings.Contains(answers[0].err.Error(), "gate") {
		t.Errorf("expected direct tool.call without gate allow refused, got err=%v answer=%v", answers[0].err, answers[0].answer)
	}
	if executions != 1 {
		t.Errorf("expected only the gate-allowed call to execute, got %d", executions)
	}
	encoded, err := json.Marshal(answers[2].answer)
	if err != nil {
		t.Fatalf("could not marshal tool answer: %v", err)
	}
	if answers[2].err != nil || !strings.Contains(string(encoded), "1. page text") {
		t.Errorf("expected allowed call answer text, got %s err=%v", encoded, answers[2].err)
	}
}

// Fix major 6: a budget refusal in the gate means the tool bridge refuses too; cancel reaches the executor.
func TestSlice28FixToolCallHonoursBudgetAndCancel(t *testing.T) {
	t.Run("budget", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.decider.decisions = []sharedmodels.ToolCallDecision{{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: "gate allows"}, {Allow: true, Rule: sharedmodels.RuleAllowed, Reason: "gate allows"}}
		request := sidecarCoreGateRequestForRun()
		request.AllowedTools = []string{"read_page"}
		request.RunID = sidecarCoreTestRunID
		request.ToolBudget = shared.NewToolBudget(shared.ToolBudgetOptions{Role: "researcher", MaxWebCalls: 1,
			MaxCallsByTool: map[string]int{"read_page": 3}})
		executions := 0
		request.ToolExecutor = func(context.Context, string, json.RawMessage) (string, error) {
			executions++
			return "ok", nil
		}
		firstInput := `{"url":"https://docs.crewai.com/a","question":"q"}`
		secondInput := `{"url":"https://docs.crewai.com/b","question":"q"}`
		steps := []sidecarCoreFakeStep{}
		for _, input := range []string{firstInput, secondInput} {
			steps = append(steps,
				sidecarCoreGateStep(`{"run_id":"`+sidecarCoreTestRunID+`","phase":"build","profile_name":"builder","tool_name":"read_page","input_json":`+input+`}`),
				sidecarCoreFakeStep{requestMethod: "tool.call", requestParams: `{"run_id":"` + sidecarCoreTestRunID + `","tool_name":"read_page","input_json":` + input + `}`},
			)
		}
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: steps, resultJSON: sidecarCoreDefaultResultJSON}
		if _, err := fixture.adapter.Run(context.Background(), request, &sidecarCoreRecordingSink{}); err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if executions != 1 {
			t.Errorf("expected one allowed execution, got %d", executions)
		}
		answers := fixture.client.recordedAnswers()
		last := answers[len(answers)-1]
		if last.err == nil && !strings.Contains(string(mustJSON(last.answer)), "not allowed") && !strings.Contains(string(mustJSON(last.answer)), "not available") && !strings.Contains(string(mustJSON(last.answer)), "gate") {
			t.Errorf("expected the budget-refused tool.call denied, got %+v", last)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		fixture := newSidecarCoreFixture()
		fixture.decider.decisions = []sharedmodels.ToolCallDecision{{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: "gate allows"}}
		request := sidecarCoreGateRequestForRun()
		request.AllowedTools = []string{"read_page"}
		request.RunID = sidecarCoreTestRunID
		ctx, cancel := context.WithCancel(context.Background())
		request.ToolExecutor = func(execCtx context.Context, _ string, _ json.RawMessage) (string, error) {
			go func() { time.Sleep(10 * time.Millisecond); cancel() }()
			select {
			case <-execCtx.Done():
				return "", execCtx.Err()
			case <-time.After(2 * time.Second):
				return "late", nil
			}
		}
		input := `{"url":"https://docs.crewai.com/tokens","question":"tokens"}`
		gate := `{"run_id":"` + sidecarCoreTestRunID + `","phase":"build","profile_name":"builder","tool_name":"read_page","input_json":` + input + `}`
		call := `{"run_id":"` + sidecarCoreTestRunID + `","tool_name":"read_page","input_json":` + input + `}`
		fixture.client.defaultRunScript = sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{
			sidecarCoreGateStep(gate), {requestMethod: "tool.call", requestParams: call},
		}, resultJSON: sidecarCoreDefaultResultJSON}
		_, _ = fixture.adapter.Run(ctx, request, &sidecarCoreRecordingSink{})
		answers := fixture.client.recordedAnswers()
		if len(answers) < 2 || !strings.Contains(string(mustJSON(answers[1].answer)), "canceled") && !strings.Contains(string(mustJSON(answers[1].answer)), "deadline") {
			t.Errorf("expected executor context cancelled, got %+v", answers)
		}
	})
}

func mustJSON(value any) json.RawMessage {
	data, _ := json.Marshal(value) //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this helper has no *testing.T
	return data
}

var _ = types.ToolCallData{}

// Fix major 7: the sidecar adapter reports the hello custom_tools capability to services.
func TestSlice28FixSidecarAdapterReportsCustomToolsCapability(t *testing.T) {
	fixture := newSidecarCoreFixture()
	reporter, ok := fixture.adapter.(interface{ SupportsCustomTools(context.Context) bool })
	if !ok {
		t.Fatal("expected the sidecar core adapter to report custom tools capability")
	}
	if reporter.SupportsCustomTools(context.Background()) {
		t.Error("expected default fake hello without custom_tools to report false")
	}
	fixture.client.customTools = true
	if !reporter.SupportsCustomTools(context.Background()) {
		t.Error("expected hello custom_tools true to report true")
	}
}
