package simulate_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/testutil"
)

func proofTestIntent(framework string) *intakemodels.IntentContract {
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	return intent
}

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
		Edges: [][2]string{{"start", "fetch_news"}},
	}
}

func proofPassingOutcome(scenario simulate.ProofScenario, framework string) simulate.ProofOutcome {
	run := simulate.ProofRunOutcome{Status: "succeeded", NodesRun: 2, NodesSkipped: 0, Outputs: map[string]any{"fetch_news": map[string]any{"title": simulate.ProofSampleNewsTitle}}}
	outcome := simulate.ProofOutcome{Status: "succeeded", Framework: framework, FrameworkSteps: 1}
	if framework == "agent-sdk" {
		outcome.AgentProofChecked = true
		outcome.AgentToolsOnlyAllowed = true
		outcome.AgentStoppedAtLimit = true
	}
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
		count := 24
		if framework == "n8n" {
			count = 2
		}
		runs := make([]simulate.ProofRunOutcome, count)
		for index := range runs {
			runs[index] = run
		}
		outcome.Runs = runs
		outcome.ScheduleRuns = scenario.ScheduleRuns
	}
	if framework == "langgraph" {
		outcome.GraphNodes = []string{"start", "fetch_news"}
		outcome.GraphEdges = [][]string{{"start", "fetch_news"}}
		outcome.ConditionalRoutes = map[string][]string{"start": {"fetch_news"}, "fetch_news": {}}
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
	for _, framework := range []string{"typescript", "python", "crewai", "langgraph", "agent-sdk", "n8n"} {
		runner := proofFakeRunner{run: func(scenario simulate.ProofScenario) (simulate.ProofOutcome, error) {
			return proofPassingOutcome(scenario, framework), nil
		}}
		sheet, err := simulate.RunProofScenarios(context.Background(), proofTestSpec(), proofTestIntent(framework), framework, runner, scenarios)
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
		outcome := proofPassingOutcome(scenarios[0], "typescript")
		testCase.breakIt(&outcome)
		runner := proofFakeRunner{run: func(simulate.ProofScenario) (simulate.ProofOutcome, error) { return outcome, nil }}
		// A workflow that sends email, so the refused-send and approval rules apply to it.
		sendingSpec := proofTestSpec()
		sendingSpec.Nodes = append(sendingSpec.Nodes, designmodels.SpecNode{ID: "send", Kind: designmodels.NodeKindAction, Block: "email.send", Effects: designmodels.NodeEffectExternalWrite})
		sheet, err := simulate.RunProofScenarios(context.Background(), sendingSpec, proofTestIntent("typescript"), "typescript", runner, scenarios)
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
	sheet, err := simulate.RunProofScenarios(context.Background(), proofTestSpec(), proofTestIntent("crewai"), "crewai", runner, simulate.ProofScenarios())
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

// F01: a product that prints another framework or no framework fails, and a framework that must run its steps
// (CrewAI, LangGraph, Agent SDK) fails the full-run row with framework_steps 0. Other scenarios may run no AI step.
func TestProofRejectsAWrongFrameworkOrZeroFrameworkSteps(t *testing.T) {
	testCases := []struct {
		name       string
		framework  string
		printed    string
		steps      int
		allRowsBad bool
	}{
		{"wrong printed framework", "typescript", "python", 1, true},
		{"empty printed framework", "typescript", "", 1, true},
		{"crewai uses no crewai step", "crewai", "crewai", 0, false},
		{"langgraph uses no langgraph step", "langgraph", "langgraph", 0, false},
		{"agent-sdk uses no sdk step", "agent-sdk", "agent-sdk", 0, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			runner := proofFakeRunner{run: func(scenario simulate.ProofScenario) (simulate.ProofOutcome, error) {
				outcome := proofPassingOutcome(scenario, testCase.printed)
				outcome.FrameworkSteps = testCase.steps
				return outcome, nil
			}}
			sheet, err := simulate.RunProofScenarios(context.Background(), proofTestSpec(), proofTestIntent(testCase.framework), testCase.framework, runner, simulate.ProofScenarios())
			if err != nil {
				t.Fatal(err)
			}
			if !sheet.Failed() {
				t.Fatalf("expected the proof sheet to fail, got %+v", sheet)
			}
			for _, row := range sheet.Rows {
				if row.ID == verifymodels.ProofRowRealEmail || row.ID == verifymodels.ProofRowAgentSDKTools {
					continue
				}
				shouldFail := testCase.allRowsBad || row.ID == verifymodels.ProofRowFullRun
				if shouldFail && row.Status != verifymodels.ProofStatusFailed {
					t.Errorf("row %s should fail, got %+v", row.ID, row)
				}
				if !shouldFail && row.Status != verifymodels.ProofStatusPassed {
					t.Errorf("row %s should pass, got %+v", row.ID, row)
				}
			}
		})
	}
}

// T5 (S06-071): a CrewAI product proves its expected agents ran and used tokens are above 0.
func TestCrewAIProofNeedsExpectedAgentsAndUsedTokens(t *testing.T) {
	spec := proofTestSpec()
	spec.Nodes = append(spec.Nodes,
		designmodels.SpecNode{ID: "write_summary", Kind: designmodels.NodeKindLLM, Block: "text.write"},
		designmodels.SpecNode{ID: "write_again", Kind: designmodels.NodeKindLLM, Block: "text.write"})
	scenarios := []simulate.ProofScenario{}
	for _, scenario := range simulate.ProofScenarios() {
		if scenario.ID == "full_run" {
			scenarios = append(scenarios, scenario)
		}
	}
	cases := []struct {
		name       string
		outcome    simulate.ProofOutcome
		wantFail   bool
		wantDetail string
	}{
		{"expected agents and tokens", simulate.ProofOutcome{Status: "succeeded", Framework: "crewai", FrameworkSteps: 1, Agents: []string{"News editor", "News editor"}, Tokens: 42}, false, ""},
		{"no expected agent", simulate.ProofOutcome{Status: "succeeded", Framework: "crewai", FrameworkSteps: 1, Agents: []string{"Other", "Other"}, Tokens: 42}, true, "expected agents did not run"},
		{"no tokens", simulate.ProofOutcome{Status: "succeeded", Framework: "crewai", FrameworkSteps: 1, Agents: []string{"News editor", "News editor"}, Tokens: 0}, true, "no used tokens"},
		{"same role expected twice, one ran", simulate.ProofOutcome{Status: "succeeded", Framework: "crewai", FrameworkSteps: 1, Agents: []string{"News editor"}, Tokens: 42}, true, "expected agents did not run"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			runner := proofFakeRunner{run: func(scenario simulate.ProofScenario) (simulate.ProofOutcome, error) {
				outcome := proofPassingOutcome(scenario, "crewai")
				outcome.FrameworkSteps = testCase.outcome.FrameworkSteps
				outcome.Agents = testCase.outcome.Agents
				outcome.Tokens = testCase.outcome.Tokens
				for index := range outcome.Runs {
					outcome.Runs[index].NodesRun = 4
				}
				return outcome, nil
			}}
			sheet, err := simulate.RunProofScenarios(context.Background(), spec, proofTestIntent("crewai"), "crewai", runner, scenarios)
			if err != nil {
				t.Fatal(err)
			}
			var row verifymodels.ProofRow
			for _, candidate := range sheet.Rows {
				if candidate.ID == verifymodels.ProofRowFullRun {
					row = candidate
				}
			}
			if testCase.wantFail {
				if row.Status != verifymodels.ProofStatusFailed || !strings.Contains(row.Detail, testCase.wantDetail) {
					t.Errorf("row = %+v, want failed with %q", row, testCase.wantDetail)
				}
			} else if row.Status != verifymodels.ProofStatusPassed {
				t.Errorf("row = %+v, want passed", row)
			}
		})
	}
}

// M5: on a branched spec the full-run expected agents are only the AI steps on the branch that really ran.
func TestCrewAIProofOnABranchedSpecExpectsOnlyAgentsThatRan(t *testing.T) {
	spec := proofTestSpec()
	spec.Nodes = append(spec.Nodes,
		designmodels.SpecNode{ID: "route", Kind: designmodels.NodeKindBranch},
		designmodels.SpecNode{ID: "write_yes", Kind: designmodels.NodeKindLLM, Block: "text.write", Role: "News editor"},
		designmodels.SpecNode{ID: "write_no", Kind: designmodels.NodeKindLLM, Block: "text.write", Role: "Skipped editor"})
	scenarios := []simulate.ProofScenario{}
	for _, scenario := range simulate.ProofScenarios() {
		if scenario.ID == "full_run" {
			scenarios = append(scenarios, scenario)
		}
	}
	for _, testCase := range []struct {
		name       string
		agents     []string
		wantFail   bool
		wantDetail string
	}{
		{"agent on the taken branch ran", []string{"News editor"}, false, ""},
		{"agent on the taken branch did not run", []string{}, true, "expected agents did not run"},
		{"only the skipped branch agent ran", []string{"Skipped editor"}, true, "expected agents did not run"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runner := proofFakeRunner{run: func(scenario simulate.ProofScenario) (simulate.ProofOutcome, error) {
				outcome := proofPassingOutcome(scenario, "crewai")
				outcome.FrameworkSteps = 1
				outcome.Tokens = 42
				outcome.Agents = testCase.agents
				outcome.Runs[0].NodesRun = len(spec.Nodes) - 1
				outcome.Runs[0].NodesSkipped = 1
				outcome.Runs[0].Outputs = map[string]any{
					"fetch_news": map[string]any{"title": simulate.ProofSampleNewsTitle},
					"write_yes":  map[string]any{"text": "written"},
				}
				return outcome, nil
			}}
			sheet, err := simulate.RunProofScenarios(context.Background(), spec, proofTestIntent("crewai"), "crewai", runner, scenarios)
			if err != nil {
				t.Fatal(err)
			}
			var row verifymodels.ProofRow
			for _, candidate := range sheet.Rows {
				if candidate.ID == verifymodels.ProofRowFullRun {
					row = candidate
				}
			}
			if testCase.wantFail {
				if row.Status != verifymodels.ProofStatusFailed || !strings.Contains(row.Detail, testCase.wantDetail) {
					t.Errorf("row = %+v, want failed with %q", row, testCase.wantDetail)
				}
			} else if row.Status != verifymodels.ProofStatusPassed {
				t.Errorf("row = %+v, want passed", row)
			}
		})
	}
}

// T4 (S06-072, S06-102): a LangGraph product proves its graph matches the design edges, took a branch, and
// continued after approval without running finished steps again.
func TestLangGraphProofNeedsDesignEdgesBranchAndApprovalResume(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "langgraph-proof",
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "has_news", Kind: designmodels.NodeKindBranch, Block: "flow.condition"},
			{ID: "write_summary", Kind: designmodels.NodeKindLLM, Block: "text.write"},
			{ID: "ask", Kind: designmodels.NodeKindHuman, Block: "approval.ask"},
			{ID: "nothing_new", Kind: designmodels.NodeKindAction, Block: "log.write"},
		},
		Edges: [][2]string{{"start", "has_news"}, {"has_news", "write_summary"}, {"has_news", "nothing_new"}, {"write_summary", "ask"}},
	}
	scenarios := []simulate.ProofScenario{}
	for _, scenario := range simulate.ProofScenarios() {
		if scenario.ID == "full_run" {
			scenarios = append(scenarios, scenario)
		}
	}
	goodOutcome := simulate.ProofOutcome{
		Status: "succeeded", Framework: "langgraph", FrameworkSteps: 3,
		GraphNodes:           []string{"start", "has_news", "write_summary", "ask", "nothing_new"},
		GraphEdges:           [][]string{{"start", "has_news"}, {"has_news", "write_summary"}, {"has_news", "nothing_new"}, {"write_summary", "ask"}},
		Branches:             map[string][]string{"has_news": {"write_summary"}},
		ConditionalRoutes:    map[string][]string{"start": {"has_news"}, "has_news": {"write_summary"}, "write_summary": {"ask"}, "ask": {}},
		ResumedAfterApproval: true, RerunSteps: []string{},
		Runs: []simulate.ProofRunOutcome{{Status: "succeeded", NodesRun: 4, NodesSkipped: 1, Outputs: map[string]any{"write_summary": map[string]any{"text": simulate.ProofSampleNewsTitle}}}},
	}
	testCases := []struct {
		name       string
		change     func(*simulate.ProofOutcome)
		wantFail   bool
		wantDetail string
	}{
		{"graph matches design, branch and resume", func(o *simulate.ProofOutcome) {}, false, ""},
		{"no graph evidence at all", func(o *simulate.ProofOutcome) {
			o.GraphNodes = nil
			o.GraphEdges = nil
			o.Branches = nil
			o.ConditionalRoutes = nil
			o.ResumedAfterApproval = false
		}, true, "no graph evidence"},
		{"edge missing from graph", func(o *simulate.ProofOutcome) {
			o.GraphEdges = o.GraphEdges[:3]
		}, true, "missing edge"},
		{"node missing from graph", func(o *simulate.ProofOutcome) {
			o.GraphNodes = []string{"start", "has_news", "write_summary", "ask"}
		}, true, "nodes"},
		{"no branch taken", func(o *simulate.ProofOutcome) { o.Branches = nil }, true, "took no branch"},
		{"branch target not a direct successor", func(o *simulate.ProofOutcome) {
			o.Branches = map[string][]string{"has_news": {"ask"}}
		}, true, "not a direct successor"},
		{"no conditional route evidence", func(o *simulate.ProofOutcome) { o.ConditionalRoutes = nil }, true, "no conditional route evidence"},
		{"conditional route target not a direct successor", func(o *simulate.ProofOutcome) {
			o.ConditionalRoutes = map[string][]string{"start": {"has_news"}, "has_news": {"write_summary"}, "write_summary": {"nothing_new"}, "ask": {}}
		}, true, "conditional route"},
		{"conditional route names unknown step", func(o *simulate.ProofOutcome) {
			o.ConditionalRoutes = map[string][]string{"start": {"has_news"}, "has_news": {"write_summary"}, "write_summary": {"ask"}, "ghost": {}}
		}, true, "not a design step"},
		{"branch route evidence disagrees with branch taken", func(o *simulate.ProofOutcome) {
			o.ConditionalRoutes = map[string][]string{"start": {"has_news"}, "has_news": {"nothing_new"}, "write_summary": {"ask"}, "ask": {}}
		}, true, "conditional route"},
		{"finished step ran again after approval", func(o *simulate.ProofOutcome) {
			o.RerunSteps = []string{"write_summary"}
		}, true, "ran again after approval"},
		{"no continuation after approval", func(o *simulate.ProofOutcome) { o.ResumedAfterApproval = false }, true, "did not continue after approval"},
		{"approval step on a branch not taken", func(o *simulate.ProofOutcome) {
			o.Branches = map[string][]string{"has_news": {"nothing_new"}}
			o.ConditionalRoutes = map[string][]string{"start": {"has_news"}, "has_news": {"nothing_new"}, "nothing_new": {}}
			o.ResumedAfterApproval = false
			o.Runs = []simulate.ProofRunOutcome{{
				Status: "succeeded", NodesRun: 3, NodesSkipped: 2,
				Outputs: map[string]any{"write_summary": map[string]any{"text": simulate.ProofSampleNewsTitle}},
			}}
		}, false, ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			outcome := goodOutcome
			outcome.Branches = map[string][]string{"has_news": {"write_summary"}}
			outcome.ConditionalRoutes = map[string][]string{"start": {"has_news"}, "has_news": {"write_summary"}, "write_summary": {"ask"}, "ask": {}}
			testCase.change(&outcome)
			runner := proofFakeRunner{run: func(simulate.ProofScenario) (simulate.ProofOutcome, error) { return outcome, nil }}
			sheet, err := simulate.RunProofScenarios(context.Background(), spec, proofTestIntent("langgraph"), "langgraph", runner, scenarios)
			if err != nil {
				t.Fatal(err)
			}
			var row verifymodels.ProofRow
			for _, candidate := range sheet.Rows {
				if candidate.ID == verifymodels.ProofRowFullRun {
					row = candidate
				}
			}
			if testCase.wantFail {
				if row.Status != verifymodels.ProofStatusFailed || !strings.Contains(row.Detail, testCase.wantDetail) {
					t.Errorf("row = %+v, want failed with %q", row, testCase.wantDetail)
				}
			} else if row.Status != verifymodels.ProofStatusPassed {
				t.Errorf("row = %+v, want passed", row)
			}
		})
	}
}

// n1: a failed check's failure-route target is part of the LangGraph conditional route evidence and is judged.
func TestLangGraphProofJudgesCheckFailureRouteEvidence(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "langgraph-check-route",
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "check", Kind: designmodels.NodeKindCheck, OnFail: "route(fix)"},
			{ID: "good", Kind: designmodels.NodeKindTransform},
			{ID: "fix", Kind: designmodels.NodeKindTransform},
		},
		Edges: [][2]string{{"start", "check"}, {"check", "good"}, {"check", "fix"}},
	}
	scenarios := []simulate.ProofScenario{}
	for _, scenario := range simulate.ProofScenarios() {
		if scenario.ID == "full_run" {
			scenarios = append(scenarios, scenario)
		}
	}
	goodOutcome := simulate.ProofOutcome{
		Status: "succeeded", Framework: "langgraph", FrameworkSteps: 3,
		GraphNodes:        []string{"start", "check", "good", "fix"},
		GraphEdges:        [][]string{{"start", "check"}, {"check", "good"}, {"check", "fix"}},
		ConditionalRoutes: map[string][]string{"start": {"check"}, "check": {"fix"}, "fix": {}},
		Outputs: map[string]any{
			"check": map[string]any{"passed": false, "failures": []any{"bad"}},
			"fix":   map[string]any{"text": simulate.ProofSampleNewsTitle},
		},
		Runs: []simulate.ProofRunOutcome{{
			Status: "succeeded", NodesRun: 4, NodesSkipped: 0,
			Outputs: map[string]any{
				"check": map[string]any{"passed": false, "failures": []any{"bad"}},
				"fix":   map[string]any{"text": simulate.ProofSampleNewsTitle},
			},
		}},
	}
	testCases := []struct {
		name       string
		change     func(*simulate.ProofOutcome)
		wantFail   bool
		wantDetail string
	}{
		{"failed check routes to its failure step", func(o *simulate.ProofOutcome) {}, false, ""},
		{"failed check route evidence missing", func(o *simulate.ProofOutcome) {
			o.ConditionalRoutes = map[string][]string{"start": {"check"}, "fix": {}}
		}, true, "failed check check"},
		{"failed check routes to normal successor", func(o *simulate.ProofOutcome) {
			o.ConditionalRoutes = map[string][]string{"start": {"check"}, "check": {"good"}, "fix": {}}
		}, true, "failed check check"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			outcome := goodOutcome
			outcome.ConditionalRoutes = map[string][]string{"start": {"check"}, "check": {"fix"}, "fix": {}}
			testCase.change(&outcome)
			runner := proofFakeRunner{run: func(simulate.ProofScenario) (simulate.ProofOutcome, error) { return outcome, nil }}
			sheet, err := simulate.RunProofScenarios(context.Background(), spec, proofTestIntent("langgraph"), "langgraph", runner, scenarios)
			if err != nil {
				t.Fatal(err)
			}
			var row verifymodels.ProofRow
			for _, candidate := range sheet.Rows {
				if candidate.ID == verifymodels.ProofRowFullRun {
					row = candidate
				}
			}
			if testCase.wantFail {
				if row.Status != verifymodels.ProofStatusFailed || !strings.Contains(row.Detail, testCase.wantDetail) {
					t.Errorf("row = %+v, want failed with %q", row, testCase.wantDetail)
				}
			} else if row.Status != verifymodels.ProofStatusPassed {
				t.Errorf("row = %+v, want passed", row)
			}
		})
	}
}

// F05: when the product runner cannot start (missing node/python or spawn error), every scenario row is not done
// with the reason, never failed as a product failure and never passed.
func TestProofRunnerInfrastructureErrorIsNotDone(t *testing.T) {
	runner := proofFakeRunner{run: func(simulate.ProofScenario) (simulate.ProofOutcome, error) {
		return simulate.ProofOutcome{}, errors.New("node not found")
	}}
	sheet, err := simulate.RunProofScenarios(context.Background(), proofTestSpec(), proofTestIntent("typescript"), "typescript", runner, simulate.ProofScenarios())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range sheet.Rows {
		if row.Status != verifymodels.ProofStatusNotDone {
			t.Errorf("row %s must be not done, got %+v", row.ID, row)
		}
		if row.ID != verifymodels.ProofRowRealEmail && row.ID != verifymodels.ProofRowAgentSDKTools && (!strings.Contains(row.Detail, "not done") || !strings.Contains(row.Detail, "node not found")) {
			t.Errorf("row %s must carry the reason once, got %+v", row.ID, row)
		}
	}
	if sheet.Failed() || !sheet.HasUnrun() || sheet.Status() == "pass" {
		t.Errorf("an infra runner error must stay not done, got failed=%v unrun=%v status=%q", sheet.Failed(), sheet.HasUnrun(), sheet.Status())
	}
}

// F11: the timeout scenario has its own label, different from the rejected approval scenario.
func TestProofScenarioLabelsAreDistinct(t *testing.T) {
	labels := map[string]string{}
	for _, scenario := range simulate.ProofScenarios() {
		labels[scenario.ID] = scenario.Label
	}
	if labels["approval_rejected"] == labels["approval_timed_out"] {
		t.Errorf("approval_rejected and approval_timed_out share the label %q", labels["approval_rejected"])
	}
	if !strings.Contains(strings.ToLower(labels["approval_timed_out"]), "time") {
		t.Errorf("expected the timed-out scenario label to name time, got %q", labels["approval_timed_out"])
	}
}

// F11/headless: the real-email row is always a refusal (not done) and no proof scenario runs it; the n8n 24-hour
// note wording is ready for slice 19.
func TestProofSheetRefusesTheRealEmailTestAndKeepsTheN8n24HourNote(t *testing.T) {
	for _, scenario := range simulate.ProofScenarios() {
		if scenario.RowID == verifymodels.ProofRowRealEmail || scenario.ID == "real_email" {
			t.Errorf("the shared scenarios must never run a real email test: %+v", scenario)
		}
	}
	runner := proofFakeRunner{run: func(scenario simulate.ProofScenario) (simulate.ProofOutcome, error) {
		return proofPassingOutcome(scenario, "typescript"), nil
	}}
	sheet, err := simulate.RunProofScenarios(context.Background(), proofTestSpec(), proofTestIntent("typescript"), "typescript", runner, simulate.ProofScenarios())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range sheet.Rows {
		if row.ID == verifymodels.ProofRowRealEmail {
			if row.Status != verifymodels.ProofStatusNotDone || !strings.Contains(row.Detail, "explicit yes") ||
				!strings.Contains(row.Detail, "only to you") || !strings.Contains(row.Detail, "never headless") {
				t.Errorf("real email must be refused as not done with its conditions, got %+v", row)
			}
		}
	}
	note := verifymodels.Proof24HourNote("n8n")
	if !strings.Contains(note, "internal/cron") || !strings.Contains(note, "twice") || verifymodels.Proof24HourNote("typescript") != "" {
		t.Errorf("unexpected 24-hour n8n note %q", note)
	}
}

// F13: a runner error with no text still says "not done" without a trailing colon and space.
func TestProofNotDoneWithAnEmptyErrorTextHasNoTrailingColon(t *testing.T) {
	runner := proofFakeRunner{run: func(scenario simulate.ProofScenario) (simulate.ProofOutcome, error) {
		return simulate.ProofOutcome{}, errors.New("")
	}}
	sheet, err := simulate.RunProofScenarios(context.Background(), proofTestSpec(), proofTestIntent("typescript"), "typescript", runner, simulate.ProofScenarios())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range sheet.Rows {
		if row.ID == verifymodels.ProofRowRealEmail {
			continue
		}
		if strings.HasSuffix(strings.TrimSpace(row.Detail), "not done:") || row.Detail == "not done: " {
			t.Errorf("row %s has trailing punctuation in %q", row.ID, row.Detail)
		}
	}
}

// F6 (slice 19 review): only n8n gets the schedule wording; TypeScript/Python with two fires in 24h keep the plain detail.
func TestProof24HoursUsesN8nWordingOnlyForN8n(t *testing.T) {
	spec := proofTestSpec()
	spec.Trigger.Cron = "0 0,12 * * *"
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			runner := proofFakeRunner{run: func(scenario simulate.ProofScenario) (simulate.ProofOutcome, error) {
				outcome := proofPassingOutcome(scenario, framework)
				if scenario.ID == "hours_24" {
					outcome.Runs = outcome.Runs[:2]
				}
				return outcome, nil
			}}
			sheet, err := simulate.RunProofScenarios(context.Background(), spec, proofTestIntent(framework), framework, runner, simulate.ProofScenarios())
			if err != nil {
				t.Fatal(err)
			}
			var detail string
			for _, row := range sheet.Rows {
				if row.ID == verifymodels.ProofRowHours24 {
					detail = row.Detail
				}
			}
			if strings.Contains(detail, "internal/cron") || strings.Contains(detail, "twice") {
				t.Errorf("%s 24h row must not use n8n schedule wording, got %q", framework, detail)
			}
			if !strings.Contains(detail, "2 of 2") {
				t.Errorf("%s 24h row should report 2 of 2, got %q", framework, detail)
			}
		})
	}
	t.Run("n8n", func(t *testing.T) {
		runner := proofFakeRunner{run: func(scenario simulate.ProofScenario) (simulate.ProofOutcome, error) {
			outcome := proofPassingOutcome(scenario, "n8n")
			if scenario.ID == "hours_24" {
				outcome.ScheduleRuns = 2
			}
			return outcome, nil
		}}
		sheet, err := simulate.RunProofScenarios(context.Background(), spec, proofTestIntent("n8n"), "n8n", runner, simulate.ProofScenarios())
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range sheet.Rows {
			if row.ID != verifymodels.ProofRowHours24 {
				continue
			}
			if !strings.Contains(row.Detail, "internal/cron") || !strings.Contains(row.Detail, "ran twice") {
				t.Errorf("n8n 24h row must keep its schedule wording, got %q", row.Detail)
			}
		}
	})
}
