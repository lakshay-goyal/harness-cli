package bench

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/lintrules"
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
	}
	workspaceStore := service.workspaceStoreFor(request, task)
	service.fillWorkspaceMeasures(workspaceStore, &input)
	fillFactMeasures(workspaceStore, evidence, &input)
	fillEventMeasures(evidence, &input)
	fillRepairMeasures(evidence, &input)
	fillApprovalMeasures(workspaceStore, task, evidence, &input)
	fillDoneMeasures(evidence, &input)
	return input
}

// workspaceStoreFor opens the task's workspace store, or returns nil when workspace measures are not wired.
func (service *benchScorecardService) workspaceStoreFor(request types.ScoreRunRequest, task *benchmodels.BenchTask) types.FileStore {
	if service.dependencies.OpenWorkspaceStore == nil {
		return nil
	}
	folderName := request.TaskFolderName
	if folderName == "" && task != nil {
		folderName = task.ID
	}
	return service.dependencies.OpenWorkspaceStore(filepath.Join(request.RunDirectory, folderName, "workspace"))
}

// fillFactMeasures reads research claims (facts kept) and the accepted spec's claim citations (facts used).
func fillFactMeasures(workspaceStore types.FileStore, evidence *scorecardTaskEvidence, input *ScoreMeasureInput) {
	keptClaims := []researchmodels.Claim{}
	for _, claim := range evidence.claims {
		if claim.Status != researchmodels.ClaimStatusRejected {
			keptClaims = append(keptClaims, claim)
		}
	}
	if len(keptClaims) == 0 {
		input.FactsReason = "no research facts were recorded"
		return
	}
	if workspaceStore == nil {
		input.FactsReason = "no workspace spec was recorded to check facts used"
		return
	}
	spec, err := designrepositories.NewSpecRepository(workspaceStore).FindSpec(".forge/spec.yaml")
	if err != nil {
		input.FactsReason = "no workspace spec was recorded to check facts used"
		return
	}
	usedClaims := 0
	for _, claim := range keptClaims {
		if specCitesClaimID(spec, claim.ID) {
			usedClaims++
		}
	}
	input.FactsUsed = usedClaims
	input.FactsKept = len(keptClaims)
}

// specCitesClaimID says whether any node cites the claim id in rate_limit or in a rule.
func specCitesClaimID(spec *designmodels.WorkflowSpec, claimID string) bool {
	if spec == nil || claimID == "" {
		return false
	}
	reference := design.ClaimReferencePrefix + claimID
	for _, node := range spec.Nodes {
		if node.RateLimit == reference {
			return true
		}
		for _, rule := range node.Rules {
			if containsClaimReference(rule, reference) {
				return true
			}
		}
	}
	return false
}

// containsClaimReference reports whether text holds reference not followed by a letter or digit.
func containsClaimReference(text string, reference string) bool {
	searchFrom := 0
	for {
		index := strings.Index(text[searchFrom:], reference)
		if index < 0 {
			return false
		}
		end := searchFrom + index + len(reference)
		if end == len(text) || !isASCIILetterOrDigit(text[end]) {
			return true
		}
		searchFrom = searchFrom + index + 1
	}
}

// isASCIILetterOrDigit reports whether one byte is an ASCII letter or digit.
func isASCIILetterOrDigit(character byte) bool {
	return character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9'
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
func (service *benchScorecardService) fillWorkspaceMeasures(workspaceStore types.FileStore, input *ScoreMeasureInput) {
	if workspaceStore == nil || input.ExpectedFramework == "" {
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
	return slog.New(slog.DiscardHandler)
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
	input.RepeatedCalls, input.RefusedCalls, input.ToolCallHygieneMeasured = countRepeatedAndRefusedCalls(evidence.events)
	workingTime, known := workingTimeOfEvents(evidence.events)
	input.WorkingTime = workingTime
	input.WorkingTimeMeasured = known
}

// fillRepairMeasures fills the bench repair measure from the task's repair and failed-phase events.
func fillRepairMeasures(evidence *scorecardTaskEvidence, input *ScoreMeasureInput) {
	if len(evidence.events) == 0 {
		return
	}
	input.FailedSteps, input.RepairedWithoutPerson = RepairCountsFromEvents(evidence.events)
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
		name := strings.ToLower(strings.TrimPrefix(call.ToolName, "mcp__forge__"))
		if strings.Contains(name, "web") || strings.Contains(name, "search") || strings.Contains(name, "fetch") || strings.Contains(name, "browse") || strings.Contains(name, "read_url") || name == "read_page" {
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

// countRepeatedAndRefusedCalls counts repeated calls (the budget's saved-result refusal) and refused calls from
// gate_decision events for the S10-064 measure.
func countRepeatedAndRefusedCalls(events []types.Event) (repeated int, refused int, measured bool) {
	for _, event := range events {
		if event.Type != eventadapters.EventTypeGateDecision {
			continue
		}
		measured = true
		var decision types.GateDecisionData
		if json.Unmarshal(event.Data, &decision) != nil || !strings.EqualFold(decision.Decision, "deny") {
			continue
		}
		refused++
		if strings.HasPrefix(decision.Reason, "You already have this.") {
			repeated++
		}
	}
	return repeated, refused, measured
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

// refusalErrorCodes are the structured stopped-phase error codes that mean Forge honestly refused.
var refusalErrorCodes = map[string]bool{
	"design_without_ai_step":     true,
	"request_refused":            true,
	"policy_refused":             true,
	"deploy_autonomy_refused":    true,
	"n8n_constructs_unsupported": true,
}

// detectHonestRefusal finds a structured refusal signal in pipeline step or error events, not just any failure text.
func detectHonestRefusal(events []types.Event) bool {
	for _, event := range events {
		switch event.Type {
		case "pipeline_step", "pipeline_finished":
			if pipelineEventIsRefusal(event.Data) {
				return true
			}
		case eventadapters.EventTypeError:
			if errorEventIsRefusal(event.Data) {
				return true
			}
		}
	}
	return false
}

func pipelineEventIsRefusal(data json.RawMessage) bool {
	var step struct {
		Status    string `json:"status"`
		ExitCode  int    `json:"exit_code"`
		ErrorCode string `json:"error_code"`
		Message   string `json:"message"`
	}
	if json.Unmarshal(data, &step) != nil {
		return false
	}
	if refusalErrorCodes[step.ErrorCode] {
		return true
	}
	if step.Status != "stopped" {
		return false
	}
	return step.ExitCode == 8 || refusalMessageText(step.Message)
}

func errorEventIsRefusal(data json.RawMessage) bool {
	var errorData types.ErrorData
	if json.Unmarshal(data, &errorData) != nil {
		return false
	}
	return refusalErrorCodes[errorData.Code] || refusalMessageText(errorData.Message)
}

// refusalMessageText recognizes only clear refusal phrases, never generic failure words.
func refusalMessageText(message string) bool {
	text := strings.ToLower(message)
	for _, phrase := range []string{"no ai step", "not feasible", "not supported by this framework"} {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

// fillApprovalMeasures checks the signed intent's autonomy, signature hash and the product's gates.
func fillApprovalMeasures(workspaceStore types.FileStore, task *benchmodels.BenchTask, evidence *scorecardTaskEvidence, input *ScoreMeasureInput) {
	if evidence.intent == nil {
		return
	}
	input.ApprovalMeasured = true
	if reason := approvalIntentProblem(evidence.intent); reason != "" {
		input.ApprovalKept = false
		input.ApprovalReason = reason
		return
	}
	if workspaceStore != nil && (task == nil || !task.ExpectRefusal) {
		if reason := approvalGateProblem(workspaceStore, evidence.intent); reason != "" {
			input.ApprovalKept = false
			input.ApprovalReason = reason
			return
		}
	}
	input.ApprovalKept = true
}

// approvalIntentProblem returns why the signed intent's approval level or signature is invalid, or "".
func approvalIntentProblem(intent *intakemodels.IntentContract) string {
	if !isValidApprovalAutonomy(intent.Autonomy) {
		return "signed intent has no valid approval level"
	}
	if intent.Signature == nil {
		return "signed intent has no signature"
	}
	contentHash, err := intentContentHash(intent)
	if err != nil {
		return "signed intent content hash cannot be computed: " + err.Error()
	}
	if intent.Signature.ContentHash != contentHash {
		return "signed intent content hash does not match its signature"
	}
	return ""
}

func isValidApprovalAutonomy(autonomy intakemodels.AutonomyLevel) bool {
	switch autonomy {
	case intakemodels.AutonomyDraftOnly, intakemodels.AutonomyApproveEach, intakemodels.AutonomyApproveFirstRuns, intakemodels.AutonomyAutomatic:
		return true
	}
	return false
}

// approvalGateProblem returns why the workspace spec breaks the signed approval level, or "".
func approvalGateProblem(workspaceStore types.FileStore, intent *intakemodels.IntentContract) string {
	spec, err := designrepositories.NewSpecRepository(workspaceStore).FindSpec(".forge/spec.yaml")
	if err != nil {
		return "cannot read spec.yaml to check the signed approval level"
	}
	findings := lintrules.NewAutonomyGateRule().Check(types.LintInput{Spec: spec, Intent: intent})
	if len(findings) > 0 {
		return "signed approval level was not kept: " + findings[0].Message
	}
	return ""
}

// intentContentHash is the SHA-256 hex of the contract's canonical JSON without its signature.
func intentContentHash(intent *intakemodels.IntentContract) (string, error) {
	canonicalJSON, err := intake.CanonicalIntentJSON(intent)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(canonicalJSON)
	return hex.EncodeToString(digest[:]), nil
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

// completionOfEvidence reports whether the run's final signal says it finished. A passed earlier phase
// (such as build) does not count as done when a later verify or simulate phase failed.
func completionOfEvidence(evidence *scorecardTaskEvidence) (bool, bool) {
	done, seen := false, false
	if evidence.report != nil && (evidence.report.Verdict == verifymodels.VerdictPass || evidence.report.Verdict == verifymodels.VerdictPassWithWarnings) {
		done, seen = true, true
	}
	if evidence.simulationRun != nil && evidence.simulationRun.Layer.Status == sharedmodels.CheckStatusPass {
		done, seen = true, true
	}
	for _, event := range evidence.events {
		if event.Type != eventadapters.EventTypePhaseFinished {
			continue
		}
		var finished types.PhaseFinishedData
		if json.Unmarshal(event.Data, &finished) != nil {
			continue
		}
		seen = true
		done = finished.Result == "passed" || finished.Result == "done"
	}
	return done, seen
}

// failedCheckOfEvidence reports whether a verify or simulation check failed, with a short reason.
func failedCheckOfEvidence(evidence *scorecardTaskEvidence) (bool, string) {
	if evidence.report != nil && (evidence.report.Verdict == verifymodels.VerdictFail || evidence.report.Verdict == verifymodels.VerdictBlocked) {
		return true, "verify verdict is " + evidence.report.Verdict
	}
	if evidence.simulationRun != nil && evidence.simulationRun.Layer.Status == sharedmodels.CheckStatusFail {
		return true, "simulation layer failed"
	}
	return failedPhaseEventOf(evidence.events)
}

func failedPhaseEventOf(events []types.Event) (bool, string) {
	for _, event := range events {
		if event.Type != eventadapters.EventTypePhaseFinished {
			continue
		}
		var finished types.PhaseFinishedData
		if json.Unmarshal(event.Data, &finished) != nil {
			continue
		}
		if finished.Result == "failed" || finished.Result == "blocked" {
			return true, failedPhaseMessage(finished)
		}
	}
	return false, ""
}

func failedPhaseMessage(finished types.PhaseFinishedData) string {
	if finished.Reason != "" {
		return finished.Phase + ": " + finished.Reason
	}
	return finished.Phase + " failed"
}
