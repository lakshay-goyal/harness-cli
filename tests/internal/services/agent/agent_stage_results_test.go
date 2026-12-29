package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// scriptedSimulationService returns one fixed simulation result.
type scriptedSimulationService struct {
	types.SimulationService
	run *verifymodels.SimulationRun
	err error
}

func (service *scriptedSimulationService) SimulatePhase(context.Context, requests.SimulateRequest) (*verifymodels.SimulationRun, error) {
	return service.run, service.err
}

// scriptedFixLoopService returns one fixed verify result.
type scriptedFixLoopService struct {
	types.FixLoopService
	outcome types.FixLoopOutcome
	err     error
}

func (service *scriptedFixLoopService) RunFixLoop(context.Context, types.FixLoopRequest) (types.FixLoopOutcome, error) {
	return service.outcome, service.err
}

// scriptedBuildService returns one fixed build result.
type scriptedBuildService struct {
	result buildmodels.BuildResult
	err    error
}

func (service *scriptedBuildService) Build(context.Context) (buildmodels.BuildResult, error) {
	return service.result, service.err
}

// scriptedDesignService returns one fixed design result.
type scriptedDesignService struct {
	designVariantFakeService
	outcome designmodels.DesignOutcome
	err     error
}

func (service *scriptedDesignService) RunDesign(context.Context, int, types.Prompter) (designmodels.DesignOutcome, error) {
	return service.outcome, service.err
}

// scriptedLintService returns one fixed lint report.
type scriptedLintService struct {
	types.SpecLintService
	report designmodels.LintReport
	err    error
}

func (service *scriptedLintService) LintSpec(string) (designmodels.LintReport, error) {
	return service.report, service.err
}

// runStageTool runs one tool of a toolbox with the given services.
func runStageTool(t *testing.T, dependencies types.ToolboxDependencies, toolName string) types.ToolResult {
	t.Helper()
	dependencies.FrameworkChangeService = &testutil.FakeFrameworkChangeService{}
	dependencies.Logger = testutil.DiscardLogger()
	toolbox := agent.NewToolbox(dependencies, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	return toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: toolName, Arguments: "{}"}, &testutil.FakeQuestionPrompter{})
}

// splitFailure cuts a failed result into the error text and the details after ToolFailureDetailsStart.
func splitFailure(t *testing.T, result types.ToolResult) (string, string) {
	t.Helper()
	errorText, details, hasDetails := strings.Cut(result.Text, "\n"+agent.ToolFailureDetailsStart+"\n")
	if !result.IsError || !strings.HasPrefix(errorText, "error: ") || !hasDetails {
		t.Fatalf("result = %+v, want an error followed by the details", result)
	}
	return errorText, details
}

// assertHoldsAll checks that the text holds every wanted part.
func assertHoldsAll(t *testing.T, text string, wantedParts ...string) {
	t.Helper()
	for _, wanted := range wantedParts {
		if !strings.Contains(text, wanted) {
			t.Errorf("text misses %q:\n%s", wanted, text)
		}
	}
}

const stageTestRunID = "run-20261222T100000-abc123"

// simulationRunWithFailures is a failed run with the given number of failed checks SC1, SC2 … after one that passed.
func simulationRunWithFailures(failedCount int) *verifymodels.SimulationRun {
	run := &verifymodels.SimulationRun{RunID: stageTestRunID, Window: "7d", TestStatus: "tested",
		Layer:      verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail},
		Assertions: []verifymodels.LedgerAssertionResult{{ID: "no_duplicate_effects", Status: sharedmodels.CheckStatusPass}}}
	for number := 1; number <= failedCount; number++ {
		run.Assertions = append(run.Assertions, verifymodels.LedgerAssertionResult{ID: fmt.Sprintf("SC%d", number),
			Status: sharedmodels.CheckStatusFail, Text: "one email a day", Observed: "2 emails", Message: "sent twice on 23 Dec"})
	}
	return run
}

// TO-1, TD-1: a failed simulation says which check failed and why, and where the whole result is.
func TestRunSimulationFailureTellsTheAgentWhichCheckFailed(t *testing.T) {
	service := &scriptedSimulationService{run: simulationRunWithFailures(1), err: simulateerrors.NewErrSimulationFailed(stageTestRunID, 1)}

	result := runStageTool(t, types.ToolboxDependencies{SimulationService: service}, "run_simulation")

	errorText, details := splitFailure(t, result)
	assertHoldsAll(t, errorText, "failed 1 ledger assertion(s)", "SC1", "one email a day", "2 emails", "sent twice on 23 Dec")
	if strings.Contains(errorText, stageTestRunID) || strings.Contains(errorText, "no_duplicate_effects") {
		t.Errorf("the error text must hold no run id and no passed check:\n%s", errorText)
	}
	assertHoldsAll(t, details, ".forge/sim/"+stageTestRunID+"/result.json", `"run_id": "`+stageTestRunID+`"`, `"status": "fail"`)
	if result.ExitCode != sharederrors.ExitCodeCheckFailed || result.ErrorCode != "simulation_failed" {
		t.Errorf("codes = %d %q, want the codes of the simulation error", result.ExitCode, result.ErrorCode)
	}
}

func TestRunSimulationFailureNamesAtMostFiveChecks(t *testing.T) {
	service := &scriptedSimulationService{run: simulationRunWithFailures(7), err: simulateerrors.NewErrSimulationFailed(stageTestRunID, 7)}

	errorText, details := splitFailure(t, runStageTool(t, types.ToolboxDependencies{SimulationService: service}, "run_simulation"))

	assertHoldsAll(t, errorText, "SC5", "2 more")
	if strings.Contains(errorText, "SC6") {
		t.Errorf("the error text names more than five checks:\n%s", errorText)
	}
	assertHoldsAll(t, details, "SC6", "SC7")
}

// Two runs that fail for the same reason have the same error text, whatever their run id is.
func TestTheSameSimulationFailureHasTheSameErrorText(t *testing.T) {
	errorTexts := []string{}
	for _, runID := range []string{"run-20261222T100000-aaaaaa", "run-20261222T110000-bbbbbb"} {
		run := simulationRunWithFailures(1)
		run.RunID = runID
		// The id of a virtual run holds the planned time and a part that is new in every simulation.
		run.Assertions[1].Message = "fire 1 (run-20261223T090000-" + runID[len(runID)-6:] + ") was not notified"
		service := &scriptedSimulationService{run: run, err: simulateerrors.NewErrSimulationFailed(runID, 1)}
		errorText, _ := splitFailure(t, runStageTool(t, types.ToolboxDependencies{SimulationService: service}, "run_simulation"))
		errorTexts = append(errorTexts, errorText)
	}
	if errorTexts[0] != errorTexts[1] {
		t.Errorf("the same failure gave two texts:\n%s\n%s", errorTexts[0], errorTexts[1])
	}
}

// A stage that failed before it had a result gives only the error, never "null" or an empty object.
func TestAFailedStageWithoutAResultGivesOnlyTheError(t *testing.T) {
	stageError := sharederrors.NewErrInvalidInput("spec", "is missing")
	runningPhase := &slice26BuildFakePhaseService{state: &sharedmodels.ProjectState{Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
		sharedmodels.PhaseDesign: {Status: sharedmodels.PhaseStatusPassed}}}}
	testCases := []struct {
		toolName     string
		dependencies types.ToolboxDependencies
	}{
		{toolName: "run_simulation", dependencies: types.ToolboxDependencies{SimulationService: &scriptedSimulationService{err: stageError}}},
		{toolName: "run_verify", dependencies: types.ToolboxDependencies{FixLoopService: &scriptedFixLoopService{err: stageError}}},
		{toolName: "run_build", dependencies: types.ToolboxDependencies{PhaseService: runningPhase, BuildService: &scriptedBuildService{err: stageError}}},
		{toolName: "run_design", dependencies: types.ToolboxDependencies{DesignService: &scriptedDesignService{err: stageError}}},
		{toolName: "lint_spec", dependencies: types.ToolboxDependencies{SpecLintService: &scriptedLintService{err: stageError}}},
		{toolName: "repair_spec", dependencies: types.ToolboxDependencies{DesignService: &slice26RepairFakeService{errors: []error{stageError}}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.toolName, func(t *testing.T) {
			toolArguments := "{}"
			if testCase.toolName == "repair_spec" {
				toolArguments = `{"reason":"fix","changes":[{"op":"remove_node","node":"a"}]}`
			}
			testCase.dependencies.FrameworkChangeService = &testutil.FakeFrameworkChangeService{}
			testCase.dependencies.Logger = testutil.DiscardLogger()
			toolbox := agent.NewToolbox(testCase.dependencies, types.ToolboxSettings{ProjectDirectory: t.TempDir()})

			result := toolbox.Run(context.Background(), types.ToolCall{Name: testCase.toolName, Arguments: toolArguments}, &testutil.FakeQuestionPrompter{})

			if !result.IsError || result.Text != "error: "+stageError.Error() {
				t.Errorf("result = %+v, want only the error line", result)
			}
			if result.ExitCode != sharederrors.ExitCodeInvalidInput || result.ErrorCode != "invalid_input" {
				t.Errorf("codes = %d %q, want the codes of the error", result.ExitCode, result.ErrorCode)
			}
		})
	}
}

// TO-2: an hourly workflow has 168 planned sends in a week. The proof and the test status must survive.
func TestRunSimulationKeepsTheTestStatusOfAnHourlyWorkflow(t *testing.T) {
	run := simulationRunWithFailures(0)
	run.Layer.Status = sharedmodels.CheckStatusPass
	run.TestStatus = "converted, not tested"
	run.Proof = &verifymodels.ProofSheet{Product: "src", Rows: []verifymodels.ProofRow{{ID: "runs", Label: "it runs", Status: "passed"}}}
	for hour := 0; hour < 168; hour++ {
		run.Timeline = append(run.Timeline, verifymodels.TimelineEntry{LocalTime: fmt.Sprintf("hour %d", hour), Connector: "email",
			Operation: "send", NodeID: "send", PayloadPreview: strings.Repeat("x", 150)})
	}

	result := runStageTool(t, types.ToolboxDependencies{SimulationService: &scriptedSimulationService{run: run}}, "run_simulation")

	if result.IsError || result.ExitCode != 0 || result.ErrorCode != "" || strings.Contains(result.Text, "(cut;") {
		t.Fatalf("result = %+v, want a whole success", result)
	}
	assertHoldsAll(t, result.Text, `"run_id": "`+stageTestRunID+`"`, "converted, not tested", "it runs", "no_duplicate_effects",
		"hour 19 ", `"timeline_lines_left_out": 148`, ".forge/sim/"+stageTestRunID+"/result.json")
	if strings.Contains(result.Text, "hour 20 ") {
		t.Error("the result shows more than the first 20 timeline lines")
	}
}

// designVariantForTest is one variant with a spec of about 9,000 characters.
func designVariantForTest(letter string) designmodels.DesignVariant {
	nodes := []designmodels.SpecNode{}
	for number := 0; number < 30; number++ {
		nodes = append(nodes, designmodels.SpecNode{ID: fmt.Sprintf("node_%d", number), Kind: "code", Prompt: strings.Repeat("p", 250)})
	}
	return designmodels.DesignVariant{Record: designmodels.VariantRecord{Letter: letter, Title: "Variant " + letter},
		Spec: &designmodels.WorkflowSpec{Nodes: nodes}, Lint: designmodels.VariantLint{Passed: true}}
}

func TestRunDesignTellsTheAgentWhichOfThreeVariantsWasPicked(t *testing.T) {
	outcome := designmodels.DesignOutcome{DesignRunID: "run-1", Recommended: "a", Picked: "b",
		Variants: []designmodels.DesignVariant{designVariantForTest("a"), designVariantForTest("b"), designVariantForTest("c")}}

	result := runStageTool(t, types.ToolboxDependencies{DesignService: &scriptedDesignService{outcome: outcome}}, "run_design")

	if result.IsError || strings.Contains(result.Text, "(cut;") {
		t.Fatalf("result = %+v, want a whole success", result)
	}
	assertHoldsAll(t, result.Text, `"picked": "b"`, `"recommended": "a"`, ".forge/spec.yaml", "Variant c")
	if strings.Index(result.Text, `"picked"`) > strings.Index(result.Text, `"variants"`) {
		t.Error("the pick must come before the variants")
	}
}

func TestRunDesignFailureShowsTheVariants(t *testing.T) {
	variant := designVariantForTest("a")
	variant.Lint = designmodels.VariantLint{Passed: false, ErrorCount: 2}
	service := &scriptedDesignService{outcome: designmodels.DesignOutcome{DesignRunID: "run-1", Variants: []designmodels.DesignVariant{variant}},
		err: designerrors.NewErrNoPickableVariant([]string{"a"}, []string{"L0-04: no approval"})}

	errorText, details := splitFailure(t, runStageTool(t, types.ToolboxDependencies{DesignService: service}, "run_design"))

	assertHoldsAll(t, errorText, "L0-04: no approval")
	assertHoldsAll(t, details, "Variant a", "fail (2 errors)")
}

// verifyOutcomeForTest is a verify run whose L1 has the given number of failed nodes.
func verifyOutcomeForTest(failedNodes int) types.FixLoopOutcome {
	nodes := []verifymodels.NodeResult{}
	for number := 0; number < failedNodes; number++ {
		nodes = append(nodes, verifymodels.NodeResult{ID: fmt.Sprintf("node_%d", number), Status: sharedmodels.CheckStatusFail,
			Failures: []sharedmodels.CheckFailure{{Assertion: "returns_json", Message: strings.Repeat("m", 900)}}})
	}
	return types.FixLoopOutcome{Verify: types.VerifyOutcome{ReportPath: "reports/verify-1.json", HTMLReportPath: "reports/verify-1.html",
		Report: &verifymodels.VerifyReport{Verdict: verifymodels.VerdictFail,
			Layers: map[string]verifymodels.LayerResult{verifymodels.LayerL1: {Status: sharedmodels.CheckStatusFail, Nodes: nodes}}}}}
}

// HE-2, TO-2: a verify that the repair loop could not finish is a normal result with the exit code of a blocked check,
// and it says why the loop stopped before the long list of problems.
func TestRunVerifyShowsWhyTheRepairStoppedForALargeReport(t *testing.T) {
	outcome := verifyOutcomeForTest(16)
	outcome.Blocked = &verifymodels.BlockedReport{StopReason: verifymodels.BlockedStopTriesExhausted, Reason: "three repairs did not help",
		NodeID: "node_0", LastVerifyReportPath: "reports/verify-1.json",
		Attempts: []verifymodels.FixAttempt{{Number: 1, NodeID: "node_0", Outcome: verifymodels.FixOutcomeStillFailing}}}
	outcome.BlockedReportPath = "reports/blocked-1.json"
	blockedError := verifyerrors.NewErrFixBudgetExhausted("reports/blocked-1.json", verifymodels.BlockedStopTriesExhausted, "node_0", "L1", "returns_json", 3)

	result := runStageTool(t, types.ToolboxDependencies{FixLoopService: &scriptedFixLoopService{outcome: outcome, err: blockedError}}, "run_verify")

	if result.IsError || result.ExitCode != sharederrors.ExitCodeBlocked || result.ErrorCode != "fix_budget_exhausted" {
		t.Fatalf("result = %+v, want a normal result with the codes of a blocked check", result)
	}
	assertHoldsAll(t, result.Text, `"verdict": "fail"`, "tries_exhausted", "three repairs did not help", ".forge/reports/blocked-1.json",
		"still_failing", "the full result is in .forge/reports/verify-1.json")
}

// TO-1: a blocked verify without a repair report still says which layer has no proof, with a path that can be read.
func TestRunVerifyFailureKeepsTheReport(t *testing.T) {
	outcome := verifyOutcomeForTest(1)
	outcome.Verify.Report.Verdict = verifymodels.VerdictBlocked
	service := &scriptedFixLoopService{outcome: outcome, err: verifyerrors.NewErrVerificationBlocked("reports/verify-1.json", []string{"L3", "L4"})}

	result := runStageTool(t, types.ToolboxDependencies{FixLoopService: service}, "run_verify")

	errorText, details := splitFailure(t, result)
	assertHoldsAll(t, errorText, "verification is blocked: L3, L4")
	if strings.Contains(errorText, "reports/") {
		t.Errorf("the error text must hold no report path:\n%s", errorText)
	}
	assertHoldsAll(t, details, `"verdict": "blocked"`, "node_0", `".forge/reports/verify-1.json"`, `".forge/reports/verify-1.html"`)
	if result.ExitCode != sharederrors.ExitCodeBlocked || result.ErrorCode != "verification_blocked" {
		t.Errorf("codes = %d %q, want the codes of the verify error", result.ExitCode, result.ErrorCode)
	}
}

func TestRunVerifySuccessHasNoExitCode(t *testing.T) {
	outcome := verifyOutcomeForTest(0)
	outcome.Verify.Report.Verdict = verifymodels.VerdictPass

	result := runStageTool(t, types.ToolboxDependencies{FixLoopService: &scriptedFixLoopService{outcome: outcome}}, "run_verify")

	if result.IsError || result.ExitCode != 0 || result.ErrorCode != "" {
		t.Errorf("result = %+v, want a success", result)
	}
	if strings.Contains(result.Text, `"blocked"`) {
		t.Errorf("a passed verify must not speak of blocked:\n%s", result.Text)
	}
}

// buildToolDependencies lets run_build start and returns the scripted build.
func buildToolDependencies(result buildmodels.BuildResult, err error) types.ToolboxDependencies {
	state := &sharedmodels.ProjectState{Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
		sharedmodels.PhaseDesign: {Status: sharedmodels.PhaseStatusPassed}}}
	return types.ToolboxDependencies{PhaseService: &slice26BuildFakePhaseService{state: state}, BuildService: &scriptedBuildService{result: result, err: err}}
}

func TestRunBuildFailureKeepsTheFailedStep(t *testing.T) {
	buildResult := buildmodels.BuildResult{Status: buildmodels.BuildStatusFailed, FailedNodeID: "summarize",
		Failure: &buildmodels.FailureDiagnosis{Cause: "code", NodeID: "summarize", Evidence: "expected 3, got 4", Fix: "write the step again"},
		Nodes: []buildmodels.NodeBuildRecord{{NodeID: "summarize", Kind: "code", Action: buildmodels.NodeBuildBuilt, L1Status: sharedmodels.CheckStatusFail,
			Failures: []sharedmodels.CheckFailure{{Assertion: "count", Message: "expected 3, got 4"}}}}}
	buildError := errors.New("the step summarize failed its tests")

	errorText, details := splitFailure(t, runStageTool(t, buildToolDependencies(buildResult, buildError), "run_build"))

	assertHoldsAll(t, errorText, "the step summarize failed its tests")
	assertHoldsAll(t, details, `"status": "failed"`, `"failed_node_id": "summarize"`, "expected 3, got 4", "write the step again")
	if strings.Index(details, `"status"`) > strings.Index(details, `"nodes"`) || strings.Index(details, `"failure"`) > strings.Index(details, `"nodes"`) {
		t.Errorf("the status and the failure must come before the nodes:\n%s", details)
	}
}

// A product that was built but never ran stays a normal result that says what is missing.
func TestRunBuildThatNeverRanSaysWhatIsMissing(t *testing.T) {
	buildResult := buildmodels.BuildResult{Status: buildmodels.BuildStatusBlocked, Export: buildmodels.FrameworkExport{Framework: "crewai", BuiltNotRun: true}}
	notRunError := builderrors.NewErrBuiltNotRun("crewai", ".forge/python", "build.install", "crewai is not installed")

	result := runStageTool(t, buildToolDependencies(buildResult, notRunError), "run_build")

	if result.IsError || result.ExitCode != sharederrors.ExitCodeBlocked || result.ErrorCode != "built_not_run" {
		t.Fatalf("result = %+v, want a normal result with the code of a blocked stage", result)
	}
	assertHoldsAll(t, result.Text, `"built_not_run": true`, `"not_finished"`, "crewai is not installed")
}

func TestLintSpecFailureReturnsTheFindings(t *testing.T) {
	service := &scriptedLintService{
		report: designmodels.LintReport{SpecPath: "spec.yaml", RulesRun: 14, Findings: []designmodels.LintFinding{
			{RuleID: "L0-04", Severity: "error", NodeID: "send", Message: "no approval before the send"}}},
		err: designerrors.NewErrLintFailed("spec.yaml", 1)}

	_, details := splitFailure(t, runStageTool(t, types.ToolboxDependencies{SpecLintService: service}, "lint_spec"))

	assertHoldsAll(t, details, "L0-04", "no approval before the send", `"node_id": "send"`, `".forge/spec.yaml"`)
}

// TO-3: a cut result names the file with the rest and never splits a character. Errors have the same limit.
func TestACutStageResultNamesItsFileAndIsValidText(t *testing.T) {
	run := simulationRunWithFailures(40)
	for index := range run.Assertions {
		run.Assertions[index].Text = strings.Repeat("ह", 200) + strings.Repeat("x", index%3)
	}
	testCases := []struct {
		name string
		err  error
	}{
		{name: "a success"},
		{name: "a failure", err: simulateerrors.NewErrSimulationFailed(stageTestRunID, 40)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := runStageTool(t, types.ToolboxDependencies{SimulationService: &scriptedSimulationService{run: run, err: testCase.err}}, "run_simulation")

			if !strings.HasSuffix(result.Text, "read it with read_project_file using offset and limit)") ||
				!strings.Contains(result.Text, "(cut; the full result is in .forge/sim/"+stageTestRunID+"/result.json") {
				t.Errorf("the notice does not name the file: %q", result.Text[max(0, len(result.Text)-300):])
			}
			if !utf8.ValidString(result.Text) || len(result.Text) > agent.MaxToolResultLength+300 {
				t.Errorf("length = %d, valid = %v; want a short valid text", len(result.Text), utf8.ValidString(result.Text))
			}
		})
	}
}

func TestALongErrorIsCutToo(t *testing.T) {
	service := &scriptedSimulationService{err: errors.New(strings.Repeat("ü", agent.MaxToolResultLength))}

	result := runStageTool(t, types.ToolboxDependencies{SimulationService: service}, "run_simulation")

	if !result.IsError || !utf8.ValidString(result.Text) || len(result.Text) > agent.MaxToolResultLength+300 {
		t.Errorf("length = %d, want the limit applied to errors", len(result.Text))
	}
	if result.ExitCode != sharederrors.ExitCodeInternalError || result.ErrorCode != "" {
		t.Errorf("codes = %d %q, want an internal error without a code", result.ExitCode, result.ErrorCode)
	}
}

// The run told the phase service about the original error, so the phase end keeps its codes.
func TestAFailedStageStillReportsTheOriginalError(t *testing.T) {
	phaseRuns := &recordingPhaseRuns{}
	stageError := simulateerrors.NewErrSimulationFailed(stageTestRunID, 1)
	service := &scriptedSimulationService{run: simulationRunWithFailures(1), err: stageError}

	runStageTool(t, types.ToolboxDependencies{PhaseRuns: phaseRuns, SimulationService: service}, "run_simulation")

	if len(phaseRuns.runErrors) != 1 || !errors.Is(phaseRuns.runErrors[0], stageError) {
		t.Errorf("run errors = %v, want the simulation error reachable", phaseRuns.runErrors)
	}
}

// A success is still JSON the model can read as one object.
func TestStageResultsAreOneJSONObject(t *testing.T) {
	run := simulationRunWithFailures(0)

	result := runStageTool(t, types.ToolboxDependencies{SimulationService: &scriptedSimulationService{run: run}}, "run_simulation")

	var decoded map[string]any
	if err := json.Unmarshal([]byte(result.Text), &decoded); err != nil {
		t.Errorf("result is not JSON: %v\n%s", err, result.Text)
	}
}

// Feature 013 (live run): a scripted run had no answer for the design pick, and the agent paid for the same design three
// times. A step that stopped at such a question is refused at once, also with other guidance.
func TestAStepThatNobodyCanAnswerIsNotRunAgain(t *testing.T) {
	for _, missing := range []error{
		sharederrors.NewErrAnswerMissing("design.single_variant", "decision", "answers.json"),
		sharederrors.NewErrPromptInputClosed("design.single_variant"),
	} {
		design := &countingDesignService{scriptedDesignService: scriptedDesignService{err: missing}}
		toolbox := agent.NewToolbox(types.ToolboxDependencies{DesignService: design, Logger: testutil.DiscardLogger(),
			FrameworkChangeService: &testutil.FakeFrameworkChangeService{}}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
		chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
			toolCallAnswer("call_1", "run_design", "{}"),
			toolCallAnswer("call_2", "run_design", `{"guidance":"the person already accepted it"}`),
			{Response: testutil.AssistantText("The question design.single_variant is open.")},
		}}
		agentService := agent.NewAgentService(types.AgentDependencies{ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger()})
		session := agentService.NewSession("m")

		if err := agentService.RunTurn(context.Background(), session, "design it", &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
			t.Fatalf("RunTurn: %v", err)
		}

		results := toolResultTexts(session)
		if design.runs != 1 || len(results) != 2 || !strings.HasPrefix(results[1], "not run: run_design stopped at a question that nobody can answer in this run") {
			t.Errorf("%v: %d design runs, results %q; want one run and then a refusal", missing, design.runs, results)
		}
	}
}

// countingDesignService counts the design runs that would be paid for.
type countingDesignService struct {
	scriptedDesignService
	runs int
}

func (service *countingDesignService) RunDesign(ctx context.Context, count int, prompter types.Prompter) (designmodels.DesignOutcome, error) {
	service.runs++
	return service.scriptedDesignService.RunDesign(ctx, count, prompter)
}
