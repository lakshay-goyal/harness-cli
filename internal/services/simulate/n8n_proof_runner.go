package simulate

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/types"
)

// n8nProofRunner runs one n8n proof scenario through the S02 import check and test copy of workflow.mock.json.
type n8nProofRunner struct {
	store     types.FileStore
	container types.N8nContainerRunner
	specHash  string
}

// RunOnce proves an n8n product: the rules pass (import file, no empty setting, no needs_setup), the pinned
// container imports it, and a test copy from workflow.mock.json runs with local stand-ins. When docker or the
// pinned image is unavailable the row says "not done: not checked: <reason>", never passed.
func (runner *n8nProofRunner) RunOnce(ctx context.Context, scenario ProofScenario) (ProofOutcome, error) {
	if runner.store == nil {
		return n8nNotDoneOutcome("the project file store is not available"), nil
	}
	const folder = "exports/n8n"
	product, failure := checkN8nProofRules(runner.store, folder, runner.specHash)
	if failure != nil {
		return *failure, nil
	}
	if runner.container == nil {
		return n8nNotDoneOutcome("no n8n container runner is available"), nil
	}
	if failure := n8nImportProofOutcome(ctx, runner.container, product.workflowJSON); failure != nil {
		return *failure, nil
	}
	testCopyJSON, failure := n8nTestCopyProofJSON(product.mock, scenario)
	if failure != nil {
		return *failure, nil
	}
	runs := n8nProofRunCount(scenario)
	execution, failure := n8nExecuteProof(ctx, runner.container, testCopyJSON, runs, scenario)
	if failure != nil {
		return *failure, nil
	}
	return buildN8nProofOutcome(scenario, product, *execution), nil
}

// checkN8nProofRules reads the n8n product and checks its rules, returning a failed outcome on any problem.
func checkN8nProofRules(store types.FileStore, folder string, specHash string) (n8nProduct, *ProofOutcome) {
	product, err := readN8nProduct(store, folder)
	if err != nil {
		outcome := n8nFailedOutcome("rules", err.Error())
		return n8nProduct{}, &outcome
	}
	rulesLevel := checkN8nRulesLevel(store, folder, product, specHash)
	if rulesLevel.Status != N8nCheckPassed {
		outcome := n8nFailedOutcome("rules", rulesLevel.Detail)
		return n8nProduct{}, &outcome
	}
	return product, nil
}

// n8nFailedOutcome is a failed proof outcome with the n8n import error code.
func n8nFailedOutcome(failedNode string, reason string) ProofOutcome {
	return ProofOutcome{Status: N8nCheckFailed, Framework: frameworkN8nName, FailedNode: failedNode,
		ErrorCode: n8nImportFailedCode, Reason: reason}
}

// n8nImportProofOutcome imports the workflow in the pinned container, returning a non-passing outcome on failure.
func n8nImportProofOutcome(ctx context.Context, container types.N8nContainerRunner, workflowJSON []byte) *ProofOutcome {
	importRun, err := container.ImportWorkflow(ctx, workflowJSON)
	if err != nil {
		outcome := n8nNotDoneOutcome("the n8n container did not start: " + err.Error())
		return &outcome
	}
	if !importRun.Available {
		outcome := n8nNotDoneOutcome(n8nUnavailableReason(importRun))
		return &outcome
	}
	if importRun.ExitCode != 0 {
		outcome := n8nFailedOutcome("import", "n8n import failed: "+strings.TrimSpace(string(importRun.Stderr)+string(importRun.Stdout)))
		return &outcome
	}
	return nil
}

// n8nTestCopyProofJSON builds and encodes the scenario's test copy, returning a failed outcome on error.
func n8nTestCopyProofJSON(mock buildmodels.N8nWorkflow, scenario ProofScenario) ([]byte, *ProofOutcome) {
	testCopy, err := buildN8nTestCopy(mock, n8nTestCopyOptionsForScenario(scenario))
	if err != nil {
		outcome := n8nFailedOutcome("test_copy", err.Error())
		return nil, &outcome
	}
	testCopyJSON, err := json.Marshal(testCopy)
	if err != nil {
		outcome := n8nFailedOutcome("test_copy", err.Error())
		return nil, &outcome
	}
	return testCopyJSON, nil
}

// n8nProofRunCount is the number of test-copy runs one scenario needs.
func n8nProofRunCount(scenario ProofScenario) int {
	if scenario.ID == "repeat_run" || scenario.ID == "hours_24" {
		return 2
	}
	return 1
}

// n8nExecuteProof runs the encoded test copy in the pinned container, returning a non-passing outcome on failure.
func n8nExecuteProof(ctx context.Context, container types.N8nContainerRunner, testCopyJSON []byte, runs int, scenario ProofScenario) (*types.N8nContainerRun, *ProofOutcome) {
	execution, err := container.ExecuteWorkflow(ctx, testCopyJSON, runs)
	if err != nil {
		outcome := n8nNotDoneOutcome("the n8n container did not start: " + err.Error())
		return nil, &outcome
	}
	if !execution.Available {
		outcome := n8nNotDoneOutcome(n8nUnavailableReason(execution))
		return nil, &outcome
	}
	if isExpectedSourceFailure(scenario, execution) {
		return &execution, nil // the run stopped on the source failure the scenario injected: that is judged
	}
	if reason := n8nExecutionFailureReason(execution, runs); reason != "" {
		outcome := n8nNotDoneOutcome(reason)
		return nil, &outcome
	}
	return &execution, nil
}

// isExpectedSourceFailure reports whether, in the source-fails scenario, the run stopped on the injected source
// failure: a workflow without a failure-log step stops there, and that stop is the result the scenario judges.
func isExpectedSourceFailure(scenario ProofScenario, execution types.N8nContainerRun) bool {
	if scenario.ID != proofScenarioSourceFails {
		return false
	}
	return strings.Contains(string(execution.Stderr)+string(execution.Stdout), n8nSourceFailedMarker)
}

// n8nExecutionFailureReason describes why a container execution result cannot be judged as a proof scenario run.
// A failed execute, a shorter run list or exit 0 with no readable output is not checked, never passed.
func n8nExecutionFailureReason(execution types.N8nContainerRun, expectedRuns int) string {
	for _, exitCode := range execution.RunExitCodes {
		if exitCode != 0 {
			detail := strings.TrimSpace(string(execution.Stderr) + string(execution.Stdout))
			if detail == "" {
				detail = fmt.Sprintf("exit code %d", exitCode)
			}
			return "the n8n container execution failed: " + detail
		}
	}
	if len(execution.RunExitCodes) < expectedRuns {
		return "the n8n container did not report every test-copy run"
	}
	if n8nRunOutputMissing(execution, expectedRuns) {
		return "the n8n container produced no readable execution output"
	}
	return ""
}

// n8nSourceFailedMarker is the text the test copy's source stand-ins throw in the source-fails scenario.
const n8nSourceFailedMarker = "forge_source_failed"

// n8nNotDoneOutcome is the honest "not checked" outcome of an unavailable n8n check.
func n8nNotDoneOutcome(reason string) ProofOutcome {
	return ProofOutcome{Status: proofStatusNotDone, Framework: frameworkN8nName, Reason: "not done: not checked: " + strings.TrimSpace(reason)}
}

// n8nTestCopyOptionsForScenario keeps the test copy replacements to feed address, AI answer, approval and send.
func n8nTestCopyOptionsForScenario(scenario ProofScenario) n8ntarget.N8nTestCopyOptions {
	options := n8ntarget.N8nTestCopyOptions{
		SampleTitle: ProofSampleNewsTitle,
		SampleLink:  ProofSampleNewsLink,
		AIAnswer:    "Summary of " + ProofSampleNewsTitle,
		Approval:    n8ntarget.N8nTestCopyApproved,
		SampleHTTP:  true, // the proof container has no network, so web reads answer with sample data
	}
	switch scenario.ID {
	case "empty_input":
		options.FeedEmpty = true
	case "source_fails":
		options.SourceFails = true
	case "output_refused":
		options.SendRefused = true
	case "approval_rejected":
		options.Approval = n8ntarget.N8nTestCopyRejected
	case "approval_timed_out":
		options.Approval = n8ntarget.N8nTestCopyTimedOut
	}
	return options
}

// buildN8nTestCopy makes the test copy: BuildTestCopy replaces the feed, AI answer, approval, send and the
// dataTable failure-log stand-in and wires the failure path to that stand-in node.
func buildN8nTestCopy(mock buildmodels.N8nWorkflow, options n8ntarget.N8nTestCopyOptions) (buildmodels.N8nWorkflow, error) {
	return n8ntarget.BuildTestCopy(mock, options)
}

// n8nMarkers are the proof-relevant markers found in one run's output.
type n8nMarkers struct {
	sends        []ProofSend
	failureLogs  int
	approval     string
	sourceFailed bool
	output       map[string]any
}

// buildN8nProofOutcome turns the test copy executions into the shared ProofOutcome shape.
func buildN8nProofOutcome(scenario ProofScenario, product n8nProduct, execution types.N8nContainerRun) ProofOutcome {
	nodeCount := len(product.report.Nodes)
	if nodeCount == 0 {
		nodeCount = len(product.workflow.Nodes)
	}
	outcome := ProofOutcome{Status: proofStatusSucceeded, Framework: frameworkN8nName, FrameworkSteps: nodeCount}
	runCount := n8nProofOutcomeRunCount(execution)
	for index := 0; index < runCount; index++ {
		run, markers := buildN8nRunOutcome(index, execution, nodeCount)
		outcome.Runs = append(outcome.Runs, run)
		outcome.FailureLogs += markers.failureLogs
		if run.Status != proofStatusSucceeded {
			outcome.Status = N8nCheckFailed
		}
		if index == 0 {
			outcome.Outputs = run.Outputs
		}
	}
	if scenario.ID == proofScenarioHours24 {
		outcome.ScheduleRuns = n8nScenarioRunCount(scenario)
	}
	return outcome
}

// n8nProofOutcomeRunCount is how many runs the execution reported, at least one.
func n8nProofOutcomeRunCount(execution types.N8nContainerRun) int {
	runCount := len(execution.RunExitCodes)
	if len(execution.Runs) > runCount {
		runCount = len(execution.Runs)
	}
	if runCount == 0 {
		return 1
	}
	return runCount
}

// buildN8nRunOutcome judges one test-copy run from its outputs, exit code and markers.
func buildN8nRunOutcome(index int, execution types.N8nContainerRun, nodeCount int) (ProofRunOutcome, n8nMarkers) {
	outputs := map[string]any{}
	if index < len(execution.Runs) && execution.Runs[index] != nil {
		outputs = execution.Runs[index]
	}
	exitCode := 0
	if index < len(execution.RunExitCodes) {
		exitCode = execution.RunExitCodes[index]
	}
	markers := n8nMarkers{output: outputs}
	collectN8nMarkers(outputs, &markers)
	run := ProofRunOutcome{Status: proofStatusSucceeded, NodesRun: nodeCount, Outputs: outputs, Sends: markers.sends}
	if exitCode != 0 {
		run.Status = N8nCheckFailed
		run.FailedNode = frameworkN8nName
		run.ErrorCode = fmt.Sprintf("runtime_exit_%d", exitCode)
	}
	if len(outputs) == 0 {
		run.Status = N8nCheckFailed
		run.FailedNode = "run"
		run.ErrorCode = "no_output"
	}
	applyN8nMarkerFailures(&run, markers)
	return run, markers
}

// applyN8nMarkerFailures turns approval, source and send markers into a failed run outcome.
func applyN8nMarkerFailures(run *ProofRunOutcome, markers n8nMarkers) {
	if markers.approval == n8ntarget.N8nTestCopyRejected || markers.approval == n8ntarget.N8nTestCopyTimedOut {
		run.Status = N8nCheckFailed
		run.FailedNode = "approval"
		run.ErrorCode = "approval_" + markers.approval
	}
	if markers.sourceFailed {
		run.Status = N8nCheckFailed
		run.FailedNode = "source"
		run.ErrorCode = "source_failed"
	}
	if anyRefusedSend(markers.sends) {
		run.Status = N8nCheckFailed
		run.FailedNode = "send"
		run.ErrorCode = "send_failed"
	}
}

// n8nScenarioRunCount is how many fire times the shared 24-hour case holds.
func n8nScenarioRunCount(scenario ProofScenario) int {
	runs, _ := scenario.Case["runs"].([]any)
	return len(runs)
}

// anyRefusedSend reports whether one of the sends was refused.
func anyRefusedSend(sends []ProofSend) bool {
	for _, send := range sends {
		if send.Refused {
			return true
		}
	}
	return false
}

// collectN8nMarkers walks one execution output tree for the markers the test copy code nodes return.
func collectN8nMarkers(value any, markers *n8nMarkers) {
	switch typed := value.(type) {
	case map[string]any:
		collectN8nMapMarkers(typed, markers)
		for _, child := range typed {
			collectN8nMarkers(child, markers)
		}
	case []any:
		for _, child := range typed {
			collectN8nMarkers(child, markers)
		}
	case []map[string]any:
		for _, child := range typed {
			collectN8nMarkers(child, markers)
		}
	}
}

// collectN8nMapMarkers reads the marker keys of one output map.
func collectN8nMapMarkers(values map[string]any, markers *n8nMarkers) {
	if refused, isSend := values["forge_send"].(bool); isSend && refused {
		refusedSend, _ := values["forge_send_refused"].(bool)
		markers.sends = append(markers.sends, ProofSend{
			Connector: "gmail", Operation: "send", Refused: refusedSend,
			Payload: map[string]any{"sent": !refusedSend, "forge_send": true},
		})
	}
	if logged, isLog := values["forge_failure_log"].(bool); isLog && logged {
		markers.failureLogs++
	}
	if approval, isApproval := values["forge_approval"].(string); isApproval {
		markers.approval = approval
	}
	if failed, isSource := values["forge_source_failed"].(bool); isSource && failed {
		markers.sourceFailed = true
	}
}
