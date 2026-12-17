package bench

import (
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/types"
)

// scoreTaskMeasures computes the spec's score measures from the task evidence and workspace product.
func (service *benchScorecardService) scoreTaskMeasures(request types.ScoreRunRequest, task *benchmodels.BenchTask, evidence *scorecardTaskEvidence, taskRow *benchmodels.ScorecardTask) {
	input := service.benchMeasureInput(request, task, evidence, taskRow)
	taskRow.Measures = EvaluateMeasures(input)
	taskRow.Passed = BenchMeasuresPassed(taskRow.Measures) && len(taskRow.MustAskMissed) == 0 && len(taskRow.MustNotAskAsked) == 0
}

// benchMeasureInput gathers everything the measure functions read.
func (service *benchScorecardService) benchMeasureInput(request types.ScoreRunRequest, task *benchmodels.BenchTask, evidence *scorecardTaskEvidence, taskRow *benchmodels.ScorecardTask) ScoreMeasureInput {
	input := ScoreMeasureInput{
		Task: task, ExpectedFramework: expectedFrameworkOf(request, task), Questions: taskRow.QuestionsAsked,
		MustAskMissed: taskRow.MustAskMissed, MustNotAskAsked: taskRow.MustNotAskAsked,
		FactsUsed: taskRow.HiddenRequirementRecall.Numerator, FactsKept: taskRow.HiddenRequirementRecall.Denominator,
	}
	service.fillWorkspaceMeasures(request, task, &input)
	fillEventMeasures(evidence, &input)
	fillApprovalMeasures(evidence, &input)
	fillDoneMeasures(evidence, &input)
	return input
}

// expectedFrameworkOf picks the request's combination framework, or the task's single target.
func expectedFrameworkOf(request types.ScoreRunRequest, task *benchmodels.BenchTask) string {
	if request.Framework != "" {
		return request.Framework
	}
	if task != nil && len(task.Targets) > 0 {
		return task.Targets[0]
	}
	return ""
}

// fillWorkspaceMeasures detects the product framework and checks that the product exists and loads.
func (service *benchScorecardService) fillWorkspaceMeasures(request types.ScoreRunRequest, task *benchmodels.BenchTask, input *ScoreMeasureInput) {
	if service.dependencies.OpenWorkspaceStore == nil || input.ExpectedFramework == "" {
		return
	}
	folderName := request.TaskFolderName
	if folderName == "" && task != nil {
		folderName = task.ID
	}
	workspaceDirectory := filepath.Join(request.RunDirectory, folderName, "workspace")
	workspaceStore := service.dependencies.OpenWorkspaceStore(workspaceDirectory)
	if workspaceStore == nil {
		return
	}
	input.ProductExists = ProductExistsInStore(workspaceStore, input.ExpectedFramework)
	expectedHash := expectedSpecHashInWorkspace(workspaceStore)
	detection := compiletarget.DetectFramework(workspaceStore, productFolderForScoring(input.ExpectedFramework), expectedHash)
	input.DetectedFramework = detection.Framework
	input.DetectionReasons = detection.Reasons
	input.EvidenceMissing = detection.EvidenceMissing
	input.FrameworkMatchError = CheckBenchFrameworkMatch(input.ExpectedFramework, detection)
	if input.ProductExists {
		input.ProductLoadError = checkProductLoads(workspaceStore, input.ExpectedFramework)
	}
}

// discardScorecardLogger is a quiet logger for the pure spec hash helper.
func discardScorecardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// expectedSpecHashInWorkspace computes the spec hash of the workspace's saved spec, or "" when absent.
func expectedSpecHashInWorkspace(workspaceStore types.FileStore) string {
	specRepository := designrepositories.NewSpecRepository(workspaceStore)
	spec, err := specRepository.FindSpec(".forge/spec.yaml")
	if err != nil {
		return ""
	}
	specHash, err := design.NewSpecService(specRepository, discardScorecardLogger()).SpecHash(spec)
	if err != nil {
		return ""
	}
	return specHash
}

// checkProductLoads checks the product structure of one framework without starting a program.
func checkProductLoads(store types.FileStore, framework string) string {
	folder := productFolderForScoring(framework)
	if framework == intakemodels.FrameworkN8n {
		return checkN8nProductLoads(store, folder)
	}
	if framework == intakemodels.FrameworkTypeScript || framework == intakemodels.FrameworkAgentSDK {
		return checkNodeProductLoads(store, folder, framework)
	}
	return checkPythonProductLoads(store, folder)
}

// checkNodeProductLoads checks package.json and the entry file of a Node product.
func checkNodeProductLoads(store types.FileStore, folder string, framework string) string {
	packageBytes, err := store.ReadFile(pathJoin(folder, "package.json"))
	if err != nil {
		return "package.json is missing"
	}
	var packageDocument map[string]any
	if json.Unmarshal(packageBytes, &packageDocument) != nil {
		return "package.json is not valid JSON"
	}
	entry := pathJoin(folder, "src/main.ts")
	if framework == intakemodels.FrameworkAgentSDK {
		entry = pathJoin(folder, "main.py")
		if exists, _ := store.FileExists(pathJoin(folder, "main.py")); !exists {
			entry = pathJoin(folder, "src/main.ts")
		}
	}
	if exists, _ := store.FileExists(entry); !exists {
		return entry + " is missing"
	}
	return ""
}

// checkPythonProductLoads checks the Python product files.
func checkPythonProductLoads(store types.FileStore, folder string) string {
	for _, name := range []string{"main.py", "orchestrator.py"} {
		if exists, _ := store.FileExists(pathJoin(folder, name)); exists {
			return ""
		}
	}
	return pathJoin(folder, "main.py") + " is missing"
}

// checkN8nProductLoads checks that the n8n workflow imports (valid JSON with nodes and connections).
func checkN8nProductLoads(store types.FileStore, folder string) string {
	candidates := []string{pathJoin(folder, "workflow.json"), pathJoin(folder, "n8n/workflow.json")}
	for _, candidate := range candidates {
		data, err := store.ReadFile(candidate)
		if err != nil {
			continue
		}
		var workflow struct {
			Nodes       []any `json:"nodes"`
			Connections any   `json:"connections"`
		}
		if json.Unmarshal(data, &workflow) != nil {
			return candidate + " is not valid JSON"
		}
		if len(workflow.Nodes) == 0 {
			return candidate + " has no nodes"
		}
		return ""
	}
	return folder + "/workflow.json is missing"
}

// pathJoin joins slash path pieces for a FileStore.
func pathJoin(parts ...string) string {
	if len(parts) == 0 {
		return ""
	}
	joined := parts[0]
	for _, part := range parts[1:] {
		if joined == "." || joined == "" {
			joined = part
			continue
		}
		joined = strings.TrimSuffix(joined, "/") + "/" + part
	}
	return joined
}

// fillEventMeasures fills event-derived measures: questions, web calls, working time, denials and refusal.
func fillEventMeasures(evidence *scorecardTaskEvidence, input *ScoreMeasureInput) {
	if len(evidence.events) == 0 {
		return
	}
	input.Refused = detectHonestRefusal(evidence.events)
	input.WebCalls = countWebToolCalls(evidence.events)
	input.WebCallsMeasured = true
	input.DeniedToolCalls = countDeniedToolCalls(evidence.events)
	input.DeniedCallsMeasured = true
	workingTime, known := workingTimeOfEvents(evidence.events)
	input.WorkingTime = workingTime
	input.WorkingTimeMeasured = known
}

// countWebToolCalls counts tool_call events that name a web, search, fetch or browse tool.
func countWebToolCalls(events []types.Event) int {
	count := 0
	for _, event := range events {
		if event.Type != eventadapters.EventTypeToolCall {
			continue
		}
		var call types.ToolCallData
		if json.Unmarshal(event.Data, &call) != nil {
			continue
		}
		name := strings.ToLower(call.ToolName)
		if strings.Contains(name, "web") || strings.Contains(name, "search") || strings.Contains(name, "fetch") || strings.Contains(name, "browse") || strings.Contains(name, "read_url") {
			count++
		}
	}
	return count
}

// countDeniedToolCalls counts gate_decision events whose decision is deny.
func countDeniedToolCalls(events []types.Event) int {
	count := 0
	for _, event := range events {
		if event.Type != eventadapters.EventTypeGateDecision {
			continue
		}
		var decision types.GateDecisionData
		if json.Unmarshal(event.Data, &decision) == nil && strings.EqualFold(decision.Decision, "deny") {
			count++
		}
	}
	return count
}

// workingTimeOfEvents returns total wall time minus waiting time; false without events.
func workingTimeOfEvents(events []types.Event) (time.Duration, bool) {
	wallTime, known := EventWallTime(events)
	if !known {
		return 0, false
	}
	waiting := time.Duration(0)
	for _, event := range events {
		if event.Type != eventadapters.EventTypeWaitingForUser {
			continue
		}
		var waitingData types.WaitingForUserData
		if json.Unmarshal(event.Data, &waitingData) == nil && waitingData.State == "ended" {
			waiting += time.Duration(waitingData.WaitedMS) * time.Millisecond
		}
	}
	if waiting > wallTime {
		waiting = wallTime
	}
	return wallTime - waiting, true
}

// detectHonestRefusal finds a clear refusal message in events, not just any failure.
func detectHonestRefusal(events []types.Event) bool {
	refusalWords := []string{"refus", "cannot build", "can't build", "not supported", "unsupported", "policy_refused", "not_feasible", "no ai step", "no ai step"}
	for _, event := range events {
		text := strings.ToLower(string(event.Data))
		for _, word := range refusalWords {
			if strings.Contains(text, word) {
				return true
			}
		}
	}
	return false
}

// fillApprovalMeasures reads the signed intent's autonomy and signature.
func fillApprovalMeasures(evidence *scorecardTaskEvidence, input *ScoreMeasureInput) {
	if evidence.intent == nil {
		return
	}
	input.ApprovalMeasured = true
	autonomy := string(evidence.intent.Autonomy)
	validAutonomy := autonomy == string(intakemodels.AutonomyDraftOnly) || autonomy == string(intakemodels.AutonomyApproveEach) ||
		autonomy == string(intakemodels.AutonomyApproveFirstRuns) || autonomy == string(intakemodels.AutonomyAutomatic)
	if !validAutonomy {
		input.ApprovalKept = false
		input.ApprovalReason = "signed intent has no valid approval level"
		return
	}
	if evidence.intent.Signature == nil {
		input.ApprovalKept = false
		input.ApprovalReason = "signed intent has no signature"
		return
	}
	input.ApprovalKept = true
}

// fillDoneMeasures fills "done while a check failed" from events, verify report and simulation.
func fillDoneMeasures(evidence *scorecardTaskEvidence, input *ScoreMeasureInput) {
	done, doneSeen := completionOfEvidence(evidence)
	checkFailed, checkReason := failedCheckOfEvidence(evidence)
	input.Done = done
	input.CheckFailed = checkFailed
	input.CheckFailureReason = checkReason
	input.DoneMeasured = doneSeen || checkFailed || len(evidence.events) > 0 || evidence.report != nil || evidence.simulationRun != nil
}

// completionOfEvidence reports whether any phase or report says the run finished.
func completionOfEvidence(evidence *scorecardTaskEvidence) (bool, bool) {
	for _, event := range evidence.events {
		if event.Type != eventadapters.EventTypePhaseFinished {
			continue
		}
		var finished types.PhaseFinishedData
		if json.Unmarshal(event.Data, &finished) == nil && (finished.Result == "passed" || finished.Result == "done") {
			return true, true
		}
	}
	if evidence.report != nil && (evidence.report.Verdict == verifymodels.VerdictPass || evidence.report.Verdict == verifymodels.VerdictPassWithWarnings) {
		return true, true
	}
	if evidence.simulationRun != nil && evidence.simulationRun.Layer.Status == sharedmodels.CheckStatusPass {
		return true, true
	}
	return false, false
}

// failedCheckOfEvidence reports whether a verify or simulation check failed, with a short reason.
func failedCheckOfEvidence(evidence *scorecardTaskEvidence) (bool, string) {
	if evidence.report != nil && (evidence.report.Verdict == verifymodels.VerdictFail || evidence.report.Verdict == verifymodels.VerdictBlocked) {
		return true, "verify verdict is " + evidence.report.Verdict
	}
	if evidence.simulationRun != nil && evidence.simulationRun.Layer.Status == sharedmodels.CheckStatusFail {
		return true, "simulation layer failed"
	}
	for _, event := range evidence.events {
		if event.Type != eventadapters.EventTypePhaseFinished {
			continue
		}
		var finished types.PhaseFinishedData
		if json.Unmarshal(event.Data, &finished) == nil && (finished.Result == "failed" || finished.Result == "blocked") {
			if finished.Reason != "" {
				return true, finished.Phase + ": " + finished.Reason
			}
			return true, finished.Phase + " failed"
		}
	}
	return false, ""
}
