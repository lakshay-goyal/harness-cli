package simulate_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	simulate "harness_cli/internal/services/simulate"
)

type proofFakeRunner struct {
	run func(scenario simulate.ProofScenario) (simulate.ProofOutcome, error)
}

func (runner proofFakeRunner) RunOnce(_ context.Context, scenario simulate.ProofScenario) (simulate.ProofOutcome, error) {
	return runner.run(scenario)
}

func proofTestSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "demo-proof", Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 * * * *", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "fetch_news", Kind: designmodels.NodeKindAction, Block: "feed.read"},
		},
	}
}

func proofPassingOutcome(scenario simulate.ProofScenario) simulate.ProofOutcome {
	run := simulate.ProofRunOutcome{Status: "succeeded", NodesRun: 2, NodesSkipped: 0, Outputs: map[string]any{"fetch_news": map[string]any{"title": simulate.ProofSampleNewsTitle}}}
	outcome := simulate.ProofOutcome{Status: "succeeded", FrameworkSteps: 1}
	switch scenario.ID {
	case "full_run":
		outcome.Runs = []simulate.ProofRunOutcome{run}
	case "repeat_run":
		first := run
		first.Sends = []simulate.ProofSend{{NodeID: "send", Connector: "gmail", Payload: map[string]any{"body": "hello"}}}
		second := run
		outcome.Runs = []simulate.ProofRunOutcome{first, second}
	case "empty_input":
		outcome.Runs = []simulate.ProofRunOutcome{run}
	case "source_fails":
		failed := simulate.ProofRunOutcome{Status: "failed", NodesRun: 1, FailedNode: "fetch_news", ErrorCode: "fetch_failed"}
		outcome.Status = "failed"
		outcome.FailureLogs = 1
		outcome.Runs = []simulate.ProofRunOutcome{failed}
	case "output_refused":
		refused := simulate.ProofRunOutcome{Status: "failed", NodesRun: 2, Sends: []simulate.ProofSend{{NodeID: "send", Connector: "gmail", Refused: true}}}
		outcome.Status = "failed"
		outcome.FailureLogs = 1
		outcome.Runs = []simulate.ProofRunOutcome{refused}
	case "approval_rejected", "approval_timed_out":
		rejected := simulate.ProofRunOutcome{Status: "failed", NodesRun: 1, ErrorCode: "approval_rejected"}
		outcome.Status = "failed"
		outcome.Runs = []simulate.ProofRunOutcome{rejected}
	case "hours_24":
		runs := make([]simulate.ProofRunOutcome, 24)
		for index := range runs {
			runs[index] = run
		}
		outcome.Runs = runs
	}
	return outcome
}

// T3/T5/T6: the scenario table is shared, every scenario passes with its documented outcome, and the sheet
// reports the framework steps and the fixed real-email not-done row.
func TestProofScenariosShareOneTableAndJudgeEveryScenario(t *testing.T) {
	scenarios := simulate.ProofScenarios()
	ids := []string{}
	for _, scenario := range scenarios {
		ids = append(ids, scenario.ID)
	}
	expected := []string{"full_run", "repeat_run", "empty_input", "source_fails", "output_refused", "approval_rejected", "approval_timed_out", "hours_24"}
	if !reflect.DeepEqual(ids, expected) {
		t.Fatalf("expected the shared scenario list %v, got %v", expected, ids)
	}
	runner := proofFakeRunner{run: func(scenario simulate.ProofScenario) (simulate.ProofOutcome, error) {
		return proofPassingOutcome(scenario), nil
	}}
	for _, framework := range []string{"typescript", "python", "crewai", "langgraph", "agent-sdk", "n8n"} {
		sheet, err := simulate.RunProofScenarios(context.Background(), proofTestSpec(), framework, runner, scenarios)
		if err != nil {
			t.Fatalf("%s: %v", framework, err)
		}
		if sheet.FrameworkSteps != 1 || !strings.Contains(sheet.Header(), "framework_steps: 1") {
			t.Errorf("%s: expected framework_steps reported, got %+v", framework, sheet)
		}
		for _, row := range sheet.Rows {
			if row.ID == verifymodels.ProofRowRealEmail {
				if row.Status != verifymodels.ProofStatusNotDone || !strings.Contains(row.Detail, "send one test") ||
					!strings.Contains(row.Detail, "explicit yes") || !strings.Contains(row.Detail, "only to you") ||
					!strings.Contains(row.Detail, "never headless") {
					t.Errorf("%s: unexpected real-email row %+v", framework, row)
				}
				continue
			}
			if row.Status != verifymodels.ProofStatusPassed {
				t.Errorf("%s: row %s should pass, got %+v", framework, row.ID, row)
			}
		}
		if len(sheet.Notes) == 0 || !strings.Contains(strings.Join(sheet.Notes, " "), "does not test speed or heavy use") {
			t.Errorf("%s: expected the speed/heavy note, got %v", framework, sheet.Notes)
		}
	}
}

// Each scenario row fails when its own rule is broken.
func TestProofScenarioRowsFailWhenTheirRuleIsBroken(t *testing.T) {
	testCases := []struct {
		scenarioID string
		breakIt    func(outcome *simulate.ProofOutcome)
	}{
		{"full_run", func(o *simulate.ProofOutcome) { o.Runs[0].NodesRun = 1 }},
		{"full_run", func(o *simulate.ProofOutcome) {
			o.Runs[0].Outputs = map[string]any{"fetch_news": map[string]any{"title": "other"}}
		}},
		{"repeat_run", func(o *simulate.ProofOutcome) {
			o.Runs[1].Sends = []simulate.ProofSend{{NodeID: "send", Payload: map[string]any{"body": "again"}}}
		}},
		{"empty_input", func(o *simulate.ProofOutcome) {
			o.Runs[0].Sends = []simulate.ProofSend{{NodeID: "send", Payload: map[string]any{"body": "news"}}}
		}},
		{"source_fails", func(o *simulate.ProofOutcome) { o.FailureLogs = 2 }},
		{"source_fails", func(o *simulate.ProofOutcome) { o.Runs[0].Sends = []simulate.ProofSend{{NodeID: "send"}} }},
		{"output_refused", func(o *simulate.ProofOutcome) {
			o.Runs[0].Sends = append(o.Runs[0].Sends, simulate.ProofSend{NodeID: "send", Refused: true})
		}},
		{"output_refused", func(o *simulate.ProofOutcome) { o.FailureLogs = 0 }},
		{"approval_rejected", func(o *simulate.ProofOutcome) { o.Runs[0].Sends = []simulate.ProofSend{{NodeID: "send"}} }},
		{"hours_24", func(o *simulate.ProofOutcome) { o.Runs = o.Runs[:23] }},
	}
	for _, testCase := range testCases {
		scenarios := []simulate.ProofScenario{}
		base := simulate.ProofScenarios()
		for _, scenario := range base {
			if scenario.ID == testCase.scenarioID {
				scenarios = append(scenarios, scenario)
			}
		}
		outcome := proofPassingOutcome(scenarios[0])
		testCase.breakIt(&outcome)
		runner := proofFakeRunner{run: func(simulate.ProofScenario) (simulate.ProofOutcome, error) { return outcome, nil }}
		sheet, err := simulate.RunProofScenarios(context.Background(), proofTestSpec(), "typescript", runner, scenarios)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range sheet.Rows {
			if row.ID == scenarios[0].RowID {
				found = true
				if row.Status != verifymodels.ProofStatusFailed {
					t.Errorf("%s: expected the row to fail when its rule is broken, got %+v", testCase.scenarioID, row)
				}
			}
		}
		if !found || !sheet.Failed() {
			t.Errorf("%s: expected a failed sheet, got %+v", testCase.scenarioID, sheet)
		}
	}
}

// When the framework package is missing every scenario row says "not done: <framework> is not installed".
func TestMissingFrameworkMakesProofRowsNotDone(t *testing.T) {
	runner := proofFakeRunner{run: func(simulate.ProofScenario) (simulate.ProofOutcome, error) {
		return simulate.ProofOutcome{Status: "not_done", NotInstalled: true, Reason: verifymodels.NotInstalledDetail("crewai")}, nil
	}}
	sheet, err := simulate.RunProofScenarios(context.Background(), proofTestSpec(), "crewai", runner, simulate.ProofScenarios())
	if err != nil {
		t.Fatal(err)
	}
	if sheet.Framework != "crewai" || !strings.Contains(sheet.Header(), "CrewAI project") || !strings.Contains(sheet.Header(), "framework_steps: 0") {
		t.Errorf("unexpected header %q", sheet.Header())
	}
	for _, row := range sheet.Rows {
		if row.Status != verifymodels.ProofStatusNotDone {
			t.Errorf("row %s must be not done, got %+v", row.ID, row)
		}
		if row.ID != verifymodels.ProofRowRealEmail && !strings.Contains(row.Detail, "not done: CrewAI is not installed") {
			t.Errorf("row %s should say not done: CrewAI is not installed, got %+v", row.ID, row)
		}
	}
	if sheet.Status() == "pass" || sheet.Status() == "" || !sheet.HasUnrun() {
		t.Errorf("a missing framework sheet must never pass, got status %q", sheet.Status())
	}
}
