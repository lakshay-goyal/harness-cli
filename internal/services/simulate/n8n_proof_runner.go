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
	product, err := readN8nProduct(runner.store, folder)
	if err != nil {
		return ProofOutcome{Status: "failed", Framework: "n8n", FailedNode: "rules", ErrorCode: "n8n_import_failed", Reason: err.Error()}, nil
	}
	rulesLevel := checkN8nRulesLevel(runner.store, folder, product, runner.specHash)
	if rulesLevel.Status != N8nCheckPassed {
		return ProofOutcome{Status: "failed", Framework: "n8n", FailedNode: "rules", ErrorCode: "n8n_import_failed", Reason: rulesLevel.Detail}, nil
	}
	if runner.container == nil {
		return n8nNotDoneOutcome("no n8n container runner is available"), nil
	}
	importRun, err := runner.container.ImportWorkflow(ctx, product.workflowJSON)
	if err != nil {
		return n8nNotDoneOutcome("the n8n container did not start: " + err.Error()), nil
	}
	if !importRun.Available {
		reason := strings.TrimSpace(importRun.UnavailableReason)
		if reason == "" {
			reason = "the pinned n8n container is not available"
		}
		return n8nNotDoneOutcome(reason), nil
	}
	if importRun.ExitCode != 0 {
		return ProofOutcome{
			Status: "failed", Framework: "n8n", FailedNode: "import", ErrorCode: "n8n_import_failed",
			Reason: "n8n import failed: " + strings.TrimSpace(string(importRun.Stderr)+string(importRun.Stdout)),
		}, nil
	}
	testCopy, err := buildN8nTestCopy(product.mock, n8nTestCopyOptionsForScenario(scenario))
	if err != nil {
		return ProofOutcome{Status: "failed", Framework: "n8n", FailedNode: "test_copy", ErrorCode: "n8n_import_failed", Reason: err.Error()}, nil
	}
	testCopyJSON, err := json.Marshal(testCopy)
	if err != nil {
		return ProofOutcome{Status: "failed", Framework: "n8n", FailedNode: "test_copy", ErrorCode: "n8n_import_failed", Reason: err.Error()}, nil
	}
	runs := 1
	if scenario.ID == "repeat_run" || scenario.ID == "hours_24" {
		runs = 2
	}
	execution, err := runner.container.ExecuteWorkflow(ctx, testCopyJSON, runs)
	if err != nil {
		return n8nNotDoneOutcome("the n8n container did not start: " + err.Error()), nil
	}
	if !execution.Available {
		reason := strings.TrimSpace(execution.UnavailableReason)
		if reason == "" {
			reason = "the pinned n8n container is not available"
		}
		return n8nNotDoneOutcome(reason), nil
	}
	if reason := n8nExecutionFailureReason(execution, runs); reason != "" {
		return n8nNotDoneOutcome(reason), nil
	}
	return buildN8nProofOutcome(scenario, product, execution), nil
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

// n8nNotDoneOutcome is the honest "not checked" outcome of an unavailable n8n check.
func n8nNotDoneOutcome(reason string) ProofOutcome {
	return ProofOutcome{Status: "not_done", Framework: "n8n", Reason: "not done: not checked: " + strings.TrimSpace(reason)}
}

// n8nTestCopyOptionsForScenario keeps the test copy replacements to feed address, AI answer, approval and send.
func n8nTestCopyOptionsForScenario(scenario ProofScenario) n8ntarget.N8nTestCopyOptions {
	options := n8ntarget.N8nTestCopyOptions{
		SampleTitle: ProofSampleNewsTitle,
		SampleLink:  ProofSampleNewsLink,
		AIAnswer:    "Summary of " + ProofSampleNewsTitle,
		Approval:    n8ntarget.N8nTestCopyApproved,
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
	outcome := ProofOutcome{Status: "succeeded", Framework: "n8n", FrameworkSteps: nodeCount}
	runCount := len(execution.RunExitCodes)
	if len(execution.Runs) > runCount {
		runCount = len(execution.Runs)
	}
	if runCount == 0 {
		runCount = 1
	}
	for index := 0; index < runCount; index++ {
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
		run := ProofRunOutcome{Status: "succeeded", NodesRun: nodeCount, Outputs: outputs, Sends: markers.sends}
		if exitCode != 0 {
			run.Status = "failed"
			run.FailedNode = "n8n"
			run.ErrorCode = fmt.Sprintf("runtime_exit_%d", exitCode)
		}
		if len(outputs) == 0 {
			run.Status = "failed"
			run.FailedNode = "run"
			run.ErrorCode = "no_output"
		}
		if markers.approval == n8ntarget.N8nTestCopyRejected || markers.approval == n8ntarget.N8nTestCopyTimedOut {
			run.Status = "failed"
			run.FailedNode = "approval"
			run.ErrorCode = "approval_" + markers.approval
		}
		if markers.sourceFailed {
			run.Status = "failed"
			run.FailedNode = "source"
			run.ErrorCode = "source_failed"
		}
		if anyRefusedSend(markers.sends) {
			run.Status = "failed"
			run.FailedNode = "send"
			run.ErrorCode = "send_failed"
		}
		outcome.Runs = append(outcome.Runs, run)
		outcome.FailureLogs += markers.failureLogs
		if run.Status != "succeeded" {
			outcome.Status = "failed"
		}
		if index == 0 {
			outcome.Outputs = outputs
		}
	}
	if scenario.ID == "hours_24" {
		outcome.ScheduleRuns = n8nScenarioRunCount(scenario)
	}
	return outcome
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
		if refused, isSend := typed["forge_send"].(bool); isSend && refused {
			refusedSend, _ := typed["forge_send_refused"].(bool)
			markers.sends = append(markers.sends, ProofSend{
				Connector: "gmail", Operation: "send", Refused: refusedSend,
				Payload: map[string]any{"sent": !refusedSend, "forge_send": true},
			})
		}
		if logged, isLog := typed["forge_failure_log"].(bool); isLog && logged {
			markers.failureLogs++
		}
		if approval, isApproval := typed["forge_approval"].(string); isApproval {
			markers.approval = approval
		}
		if failed, isSource := typed["forge_source_failed"].(bool); isSource && failed {
			markers.sourceFailed = true
		}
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
