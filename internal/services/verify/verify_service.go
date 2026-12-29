package verify

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/types"
)

// Texts the verify service writes into notes and failures.
const (
	verifyIntentArtifact          = "intent.yaml"
	verifyNoHTMLWriterNote        = "html report not written: no renderer configured"
	verifyBranchProvisionalNote   = "branch node: L1 status comes from the L2 edge tests"
	verifyBranchNeedsL2Note       = "branch node needs L2; run the full ladder"
	verifyCostUnavailableNote     = "cost projection unavailable: "
	verifyBuildCostUnavailable    = "build cost unavailable: "
	verifyAssertionAgentEvalInfra = "agent_eval_infra"
	verifyAssertionAgentEvalCases = "agent_eval_cases"
	verifyProgressLabel           = "verify layers"
	verifyJudgeFellBackMetric     = "judge_fell_back"
	verifyJudgeFellBackValue      = "true"
	verifyN8nL1NotChecked         = "not checked: n8n products run in n8n, not with node; L1 node tests are not checked here (covered by the n8n container check/proof)"
	verifyN8nL2NotChecked         = "not checked: n8n products run in n8n, not with node; L2 edge tests are not checked here (covered by the n8n container check/proof)"
	verifyNotCheckedAssertion     = "not_checked"
	verifyN8nCheckLedgerKey       = "n8n_check"
)

// verifyService is the implementation of VerifyService. It keeps the dependencies exactly as they were given.
type verifyService struct {
	dependencies types.VerifyDependencies
	logger       *slog.Logger
}

// verifyRun is everything one verify run has learned so far. The ladder steps fill it in order.
type verifyRun struct {
	request         requests.VerifyRequest
	spec            *designmodels.WorkflowSpec
	specHash        string
	intent          *intakemodels.IntentContract
	runtime         string
	topLayer        string
	dataEdges       bool
	fastPath        bool
	stopped         bool                                // a mandatory layer did not pass, so no higher layer runs
	layers          map[string]verifymodels.LayerResult // the layers run so far
	runNotes        []string                            // notes about the whole run; they go on L0
	nodeLayerStatus sharedmodels.CheckStatus            // L1's own status before its nodes are counted
	simulationRunID string
	judgeFellBack   bool
	recordedRunIDs  map[string]bool // run ids in the event log; nil until the first agent node lists it (R26)
}

// NewVerifyService builds the ladder. It returns ErrVerifyMisconfigured naming the first nil dependency.
func NewVerifyService(dependencies types.VerifyDependencies) (types.VerifyService, error) {
	if err := guardVerifyDependencies(dependencies); err != nil {
		return nil, err
	}
	return &verifyService{dependencies: dependencies, logger: dependencies.Logger}, nil
}

// Verify runs the ladder and returns only the report and the verdict error (06-contracts.md §5).
func (service *verifyService) Verify(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, error) {
	outcome, err := service.RunVerification(ctx, request)
	return outcome.Report, err
}

// RunVerification is `forge verify`: it runs the ladder L0 → L4 bottom-up, saves the report and, on a passing
// full run, approves the verify_thresholds gate. A failing verdict comes back with the outcome and its typed error.
func (service *verifyService) RunVerification(ctx context.Context, request requests.VerifyRequest) (types.VerifyOutcome, error) {
	// 1. Check the request, then load the spec, its hash and the intent before anything else.
	if err := request.Validate(); err != nil {
		return types.VerifyOutcome{}, err
	}
	run, err := service.loadVerifyRun(request)
	if err != nil {
		return types.VerifyOutcome{}, err
	}
	if err := guardVerifyNodesExist(run.spec, request); err != nil {
		return types.VerifyOutcome{}, err
	}

	// 2. A full run starts the verify phase, which needs the build phase passed. The framework must be the signed one.
	if err := service.startVerifyPhase(ctx, run); err != nil {
		return types.VerifyOutcome{}, err
	}

	// 3. Run the ladder bottom-up. A layer starts only after the mandatory ones below it pass or warn.
	//    Only a cancellation stops the run here; every other layer error becomes that layer's status.
	if err := service.runLayersBottomUp(ctx, run); err != nil {
		return types.VerifyOutcome{}, err
	}

	// 4. Build the report with its verdict and cost, then save the JSON report and the HTML page.
	report := service.buildVerifyReport(run)
	outcome, err := service.saveVerifyReport(report)
	if err != nil {
		return outcome, err
	}

	// 5. Move the phase only now, so it always points at a saved report: approve the gate or block the phase.
	if err := service.recordVerifyGate(ctx, run, &outcome); err != nil {
		return outcome, err
	}

	// 6. Turn the verdict into its typed error (none for a pass).
	service.logger.Info("verify finished", "verdict", report.Verdict, "report_path", outcome.ReportPath)
	return outcome, VerdictError(report, outcome.ReportPath)
}

// runLayersBottomUp runs lint, node, edge, simulation and intent layers in that order. Only a cancellation
// stops the run here; every other layer error becomes that layer's status.
func (service *verifyService) runLayersBottomUp(ctx context.Context, run *verifyRun) error {
	if err := service.runLintLayer(run); err != nil {
		return err
	}
	service.decideVerifyFastPath(run)
	if err := service.runNodeLayer(ctx, run); err != nil {
		return err
	}
	if err := service.runEdgeLayer(ctx, run); err != nil {
		return err
	}
	service.fillBranchNodesFromEdges(run)
	if err := service.runSimulationLayer(ctx, run); err != nil {
		return err
	}
	return service.runIntentLayer(ctx, run)
}

// loadVerifyRun loads the spec, its hash and the intent (R03). Their errors come back unchanged, except that a
// missing intent.yaml becomes ErrVerifyInputMissing.
func (service *verifyService) loadVerifyRun(request requests.VerifyRequest) (*verifyRun, error) {
	spec, err := service.dependencies.SpecService.GetSpec(defaultVerifySpecPath)
	if err != nil {
		return nil, err
	}
	specHash, err := service.dependencies.SpecService.SpecHash(spec)
	if err != nil {
		return nil, err
	}
	intent, err := service.dependencies.IntentRepository.FindIntent()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, verifyerrors.NewErrVerifyInputMissing(verifyIntentArtifact)
	}
	if err != nil {
		return nil, err
	}
	runtime := ""
	if program, programError := shared.ProductProgramFor(intent.Target); programError == nil {
		runtime = program.Runtime
	}
	run := &verifyRun{
		request:   request,
		spec:      spec,
		specHash:  specHash,
		intent:    intent,
		runtime:   runtime,
		topLayer:  request.EffectiveTopLayer(),
		dataEdges: HasDataEdges(spec),
		layers:    map[string]verifymodels.LayerResult{},
		runNotes:  intake.FrameworkTestNotes(intent),
	}
	return run, nil
}

// startVerifyPhase starts the verify phase on a full run only (R05, D04) and notes why a partial run never does. The
// phase start checks the framework; a partial run checks it here.
func (service *verifyService) startVerifyPhase(ctx context.Context, run *verifyRun) error {
	service.logger.Info("verify started", "top_layer", run.topLayer, "scoped_count", len(run.request.ScopedNodeIDs), "full", run.request.Full)
	if !run.request.IsFullRun() {
		run.runNotes = append(run.runNotes, verifyPartialRunNote(run.request))
		return intake.GuardStage(ctx, service.dependencies.FrameworkChangeService, nil, intake.FrameworkStageVerify, intake.FrameworkCheckStart)
	}
	if err := service.dependencies.PhaseService.StartPhase(sharedmodels.PhaseVerify); err != nil {
		service.logger.Error("could not start the verify phase", "error", err)
		return err
	}
	return nil
}

// verifyPartialRunNote is "partial run: node <id>" or "partial run: up to <layer>".
func verifyPartialRunNote(request requests.VerifyRequest) string {
	if request.NodeID != "" {
		return VerifyNotePartial + "node " + request.NodeID
	}
	return VerifyNotePartial + "up to " + request.EffectiveTopLayer()
}

// finishVerifyLayer records a layer, logs it and stops the ladder when a mandatory layer did not pass (R06).
func (service *verifyService) finishVerifyLayer(run *verifyRun, layerName string, layer verifymodels.LayerResult) {
	if shouldStopVerifyLadder(run, layerName, layer) {
		layer.Notes = append(layer.Notes, fmt.Sprintf("%s%s is %s", VerifyNoteNotRun, layerName, shared.EffectiveLayerStatus(layer)))
		run.stopped = true
	}
	_, alreadyFinished := run.layers[layerName]
	run.layers[layerName] = layer
	if !alreadyFinished {
		service.emitVerifyProgress(run, len(run.layers))
	}
	service.logger.Info("verify layer done", "layer", layerName, "status", string(layer.Status))
}

// emitVerifyProgress reports how many layers of the ladder are done, out of the layers this run covers.
func (service *verifyService) emitVerifyProgress(run *verifyRun, done int) {
	if service.dependencies.EventRunID == nil {
		return
	}
	shared.EmitProgress(service.dependencies.EventSink, service.dependencies.EventRunID(), verifyProgressLabel, done, verifyProgressTotal(run))
}

// verifyProgressTotal is how many layers the run's top layer covers.
func verifyProgressTotal(run *verifyRun) int {
	total := verifyLayerIndex(run.topLayer) + 1
	if total < 1 {
		total = 1
	}
	if total > len(verifyLadderOrder) {
		total = len(verifyLadderOrder)
	}
	return total
}

// layerFromServiceError turns a layer service error into the layer result (R16). A cancellation comes back as
// ErrVerificationCancelled, which ends the run with no report.
func (service *verifyService) layerFromServiceError(layerName string, err error) (verifymodels.LayerResult, error) {
	layer, ok := LayerResultFromError(layerName, err)
	if !ok {
		return verifymodels.LayerResult{}, verifyerrors.NewErrVerificationCancelled(err)
	}
	service.logger.Warn("verify layer could not run", "layer", layerName, "status", string(layer.Status), "error", err)
	return layer, nil
}

// runLintLayer is L0: lint the spec (R07).
func (service *verifyService) runLintLayer(run *verifyRun) error {
	lintReport, err := service.dependencies.LintService.LintSpec(defaultVerifySpecPath)
	var lintFailed *designerrors.ErrLintFailed
	if err != nil && !errors.As(err, &lintFailed) {
		layer, cancelError := service.layerFromServiceError(verifymodels.LayerL0, err)
		if cancelError != nil {
			return cancelError
		}
		service.finishVerifyLayer(run, verifymodels.LayerL0, layer)
		return nil
	}
	service.finishVerifyLayer(run, verifymodels.LayerL0, lintLayerResult(lintReport, lintFailed != nil))
	return nil
}

// lintLayerResult is fail with one failure per error finding (at most 20), warn with warnings only, else pass.
// ErrLintFailed always means fail, even when the report holds no error finding.
func lintLayerResult(lintReport designmodels.LintReport, lintFailed bool) verifymodels.LayerResult {
	layer := verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Rules: lintReport.RulesRun}
	errorCount := 0
	for _, finding := range lintReport.Findings {
		if finding.Severity == designmodels.LintSeverityWarning {
			layer.Notes = append(layer.Notes, shared.LintWarningLine(finding))
		}
		if finding.Severity == designmodels.LintSeverityWarning && layer.Status == sharedmodels.CheckStatusPass {
			layer.Status = sharedmodels.CheckStatusWarn
		}
		if finding.Severity != designmodels.LintSeverityError {
			continue
		}
		errorCount++
		if errorCount <= MaxVerifyLayerFailures {
			layer.Failures = append(layer.Failures, sharedmodels.CheckFailure{Assertion: finding.RuleID, Message: finding.Message, NodeID: finding.NodeID})
		}
	}
	if errorCount > 0 || lintFailed {
		layer.Status = sharedmodels.CheckStatusFail
	}
	if errorCount > MaxVerifyLayerFailures {
		layer.Notes = append(layer.Notes, fmt.Sprintf("%d of %d lint errors shown", MaxVerifyLayerFailures, errorCount))
	}
	return layer
}

// decideVerifyFastPath takes the L0-only fast path on a full run without --full when L0 passed and the spec is
// read-only and low-blast (R08, R09): L1..L4 are recorded as skipped and none of them runs.
func (service *verifyService) decideVerifyFastPath(run *verifyRun) {
	if run.stopped || !run.request.IsFullRun() || run.request.Full {
		return
	}
	decision := DecideFastPath(run.spec, run.intent)
	if !decision.Eligible {
		return
	}
	fastPathNote := VerifyNoteFastPath + strings.Join(decision.Reasons, "; ")
	for _, layerName := range []string{verifymodels.LayerL1, verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4} {
		run.layers[layerName] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusSkipped, Notes: []string{fastPathNote}}
		service.emitVerifyProgress(run, len(run.layers))
	}
	run.runNotes = append(run.runNotes, fastPathNote)
	run.fastPath = true
}

// runNodeLayer is L1 (R10, R11, R12, R15): the runner tests the nodes whose kind has test files, the llm and agent
// evals score their nodes, branch nodes wait for L2, and reusable results of a scoped re-verify are carried.
func (service *verifyService) runNodeLayer(ctx context.Context, run *verifyRun) error {
	if !shouldVerifyLayerRun(run, verifymodels.LayerL1) {
		return nil
	}
	chosenNodes := verifyChosenNodes(run.spec, run.request)
	carriedResults, carriedNotes := service.carryOverNodeResults(run, chosenNodes)

	if run.runtime == shared.RuntimeN8n {
		service.finishN8nNodeLayer(run, chosenNodes, carriedNotes)
		return nil
	}

	// The runner is called once, with only the re-run nodes whose kind has S39 test files.
	runnerResults, runnerStatus, err := service.runNodeTests(ctx, chosenNodes, carriedResults)
	if err != nil {
		layer, cancelError := service.layerFromServiceError(verifymodels.LayerL1, err)
		if cancelError != nil {
			return cancelError
		}
		service.finishVerifyLayer(run, verifymodels.LayerL1, layer)
		return nil
	}

	layer := verifymodels.LayerResult{Notes: carriedNotes}
	for _, node := range chosenNodes {
		nodeResult, found := carriedResults[node.ID]
		if !found {
			nodeResult, err = service.verifyOneNode(ctx, run, node, runnerResults[node.ID])
			if err != nil {
				return err
			}
		}
		layer.Nodes = append(layer.Nodes, nodeResult)
	}
	layer.Notes = append(layer.Notes, skippedTestNotes(layer.Nodes)...)
	if verifyHasBranchNode(chosenNodes) {
		layer.Notes = append(layer.Notes, verifyBranchProvisionalNote)
	}
	run.nodeLayerStatus = runnerStatus
	layer.Status = verifyNodeLayerStatus(runnerStatus, layer.Nodes)
	service.finishVerifyLayer(run, verifymodels.LayerL1, layer)
	return nil
}

// skippedTestNotes says for each step why one of its tests skipped itself.
func skippedTestNotes(nodes []verifymodels.NodeResult) []string {
	notes := []string{}
	for _, node := range nodes {
		if node.SkipReason != "" {
			notes = append(notes, "step "+node.ID+": "+node.SkipReason)
		}
	}
	return notes
}

// finishN8nNodeLayer records L1 for an n8n product: Node test files do not exist for it, so no runner or eval is
// called and every node is an honest not-checked (unknown) result; the n8n container check and proof cover it.
func (service *verifyService) finishN8nNodeLayer(run *verifyRun, chosenNodes []designmodels.SpecNode, carriedNotes []string) {
	layer := verifymodels.LayerResult{Notes: append(append([]string{}, carriedNotes...), verifyN8nL1NotChecked)}
	for _, node := range chosenNodes {
		failure := sharedmodels.CheckFailure{Assertion: verifyNotCheckedAssertion, Message: verifyN8nL1NotChecked, NodeID: node.ID}
		layer.Nodes = append(layer.Nodes, verifymodels.NodeResult{ID: node.ID, Kind: node.Kind, Status: sharedmodels.CheckStatusUnknown, Failures: []sharedmodels.CheckFailure{failure}})
	}
	run.nodeLayerStatus = sharedmodels.CheckStatusUnknown
	layer.Status = verifyNodeLayerStatus(sharedmodels.CheckStatusUnknown, layer.Nodes)
	service.finishVerifyLayer(run, verifymodels.LayerL1, layer)
}

// verifyChosenNodes returns the nodes L1 looks at, in spec order: the one --node, or every node.
func verifyChosenNodes(spec *designmodels.WorkflowSpec, request requests.VerifyRequest) []designmodels.SpecNode {
	chosenNodes := []designmodels.SpecNode{}
	for _, node := range spec.Nodes {
		if request.NodeID == "" || node.ID == request.NodeID {
			chosenNodes = append(chosenNodes, node)
		}
	}
	return chosenNodes
}

// carryOverNodeResults keeps, on a scoped re-verify, the earlier result of every node that is not scoped and is
// provably reusable: same id and kind, status pass or warn, in a readable latest report (R15, D09).
// It adds the scoped note to the run and returns the carried results with their notes.
func (service *verifyService) carryOverNodeResults(run *verifyRun, chosenNodes []designmodels.SpecNode) (map[string]verifymodels.NodeResult, []string) {
	carriedResults := map[string]verifymodels.NodeResult{}
	carriedNotes := []string{}
	if len(run.request.ScopedNodeIDs) == 0 {
		return carriedResults, carriedNotes
	}
	latestReport, err := service.dependencies.ReportRepository.FindLatestReport()
	if err != nil {
		// No readable earlier report: every node re-runs. A missing report is normal; any other error is logged.
		if !errors.Is(err, fs.ErrNotExist) {
			service.logger.Warn("latest report unreadable; every node re-runs", "error", err)
		}
		latestReport = nil
	}
	for _, node := range chosenNodes {
		earlierResult, reusable := reusableNodeResult(latestReport, node, run.request.ScopedNodeIDs)
		if !reusable {
			continue
		}
		carriedResults[node.ID] = earlierResult
		carriedNotes = append(carriedNotes, fmt.Sprintf("%s%s from the report of %s", VerifyNoteCarried, node.ID, latestReport.CreatedAt.UTC().Format(time.RFC3339)))
	}
	rerunCount := len(chosenNodes) - len(carriedResults)
	run.runNotes = append(run.runNotes, fmt.Sprintf("%s%d re-run, %d carried", VerifyNoteScoped, rerunCount, len(carriedResults)))
	return carriedResults, carriedNotes
}

// reusableNodeResult returns the earlier L1 result of a node when it may be carried over. Scoped nodes and branch
// nodes (always rebuilt from the L2 edges) are never carried.
func reusableNodeResult(latestReport *verifymodels.VerifyReport, node designmodels.SpecNode, scopedNodeIDs []string) (verifymodels.NodeResult, bool) {
	if latestReport == nil || node.Kind == designmodels.NodeKindBranch || verifyContainsNodeID(scopedNodeIDs, node.ID) {
		return verifymodels.NodeResult{}, false
	}
	for _, earlierResult := range latestReport.Layers[verifymodels.LayerL1].Nodes {
		if earlierResult.ID != node.ID || earlierResult.Kind != node.Kind {
			continue
		}
		reusable := earlierResult.Status == sharedmodels.CheckStatusPass || earlierResult.Status == sharedmodels.CheckStatusWarn
		return earlierResult, reusable
	}
	return verifymodels.NodeResult{}, false
}

// verifyContainsNodeID reports whether the node id is in the list.
func verifyContainsNodeID(nodeIDs []string, wantedNodeID string) bool {
	for _, nodeID := range nodeIDs {
		if nodeID == wantedNodeID {
			return true
		}
	}
	return false
}

// runNodeTests calls the L1 runner once with the re-run nodes whose kind has test files, and returns their
// results by node id plus the runner's own layer status. With no such node the runner is not called.
func (service *verifyService) runNodeTests(ctx context.Context, chosenNodes []designmodels.SpecNode, carriedResults map[string]verifymodels.NodeResult) (map[string]*verifymodels.NodeResult, sharedmodels.CheckStatus, error) {
	testedNodeIDs := []string{}
	for _, node := range chosenNodes {
		_, carried := carriedResults[node.ID]
		if !carried && build.NodeKindHasL1Tests(node.Kind) {
			testedNodeIDs = append(testedNodeIDs, node.ID)
		}
	}
	resultsByID := map[string]*verifymodels.NodeResult{}
	if len(testedNodeIDs) == 0 {
		return resultsByID, sharedmodels.CheckStatusPass, nil
	}
	runnerLayer, err := service.dependencies.NodeTestService.RunNodeTests(ctx, testedNodeIDs)
	if err != nil {
		return nil, "", err
	}
	for index := range runnerLayer.Nodes {
		resultsByID[runnerLayer.Nodes[index].ID] = &runnerLayer.Nodes[index]
	}
	return resultsByID, runnerLayer.Status, nil
}

// verifyOneNode builds the L1 result of one re-run node: runner result for tested kinds, eval result for llm and
// agent nodes, a provisional skipped result for branch nodes; then the threshold cross-check (R11, R12).
func (service *verifyService) verifyOneNode(ctx context.Context, run *verifyRun, node designmodels.SpecNode, runnerResult *verifymodels.NodeResult) (verifymodels.NodeResult, error) {
	var evalResult *verifymodels.NodeResult
	var err error
	switch node.Kind {
	case designmodels.NodeKindBranch:
		return verifymodels.NodeResult{ID: node.ID, Kind: node.Kind, Status: sharedmodels.CheckStatusSkipped}, nil
	case designmodels.NodeKindLLM:
		evalResult, err = service.evaluateLLMNode(ctx, node, run.request.K)
	case designmodels.NodeKindAgent:
		evalResult, err = service.evaluateAgentNode(ctx, run, node)
	}
	if err != nil {
		return verifymodels.NodeResult{}, err
	}
	return CheckNodeThresholds(node, MergeNodeResults(node, runnerResult, evalResult)), nil
}

// evaluateLLMNode runs the S40 evals of one llm node. An eval error becomes the node's status (R16).
func (service *verifyService) evaluateLLMNode(ctx context.Context, node designmodels.SpecNode, samples int) (*verifymodels.NodeResult, error) {
	evalResult, err := service.dependencies.LLMEvalService.EvaluateNode(ctx, node.ID, samples)
	if err != nil {
		return service.nodeFromServiceError(node, err)
	}
	return &evalResult, nil
}

// evaluateAgentNode records the node's missing eval runs, then scores the recorded runs with S41 (R10, R26–R28).
func (service *verifyService) evaluateAgentNode(ctx context.Context, run *verifyRun, node designmodels.SpecNode) (*verifymodels.NodeResult, error) {
	problemResult, err := service.recordMissingAgentEvalRuns(ctx, run, node)
	if err != nil || problemResult != nil {
		return problemResult, err
	}
	evalResult, err := service.dependencies.TrajectoryEvalService.EvaluateAgentNode(ctx, node.ID)
	if err != nil {
		return service.nodeFromServiceError(node, err)
	}
	return &evalResult, nil
}

// nodeFromServiceError turns an eval service error into the node's result, like a layer error (R16).
func (service *verifyService) nodeFromServiceError(node designmodels.SpecNode, err error) (*verifymodels.NodeResult, error) {
	layer, cancelError := service.layerFromServiceError(verifymodels.LayerL1, err)
	if cancelError != nil {
		return nil, cancelError
	}
	failures := []sharedmodels.CheckFailure{}
	for _, failure := range layer.Failures {
		failure.NodeID = node.ID
		failures = append(failures, failure)
	}
	return &verifymodels.NodeResult{ID: node.ID, Kind: node.Kind, Status: layer.Status, Failures: failures}, nil
}

// recordMissingAgentEvalRuns asks the agent eval runner to record every visible case of an agent node that has no
// run yet, one case after another (R26). It returns a result when the node must not be scored (R27), and
// ErrVerificationCancelled on a cancellation. A nil runner records nothing (R28).
func (service *verifyService) recordMissingAgentEvalRuns(ctx context.Context, run *verifyRun, node designmodels.SpecNode) (*verifymodels.NodeResult, error) {
	if service.dependencies.AgentEvalRunner == nil {
		return nil, nil
	}
	evalCases, problemResult := service.loadAgentEvalCases(node)
	if problemResult != nil || len(evalCases) == 0 {
		return problemResult, nil
	}
	recordedRunIDs, err := service.recordedAgentEvalRunIDs(run)
	if err != nil {
		return agentEvalProblem(node, sharedmodels.CheckStatusErrorInfra, verifyAssertionAgentEvalInfra, err), nil
	}
	for _, evalCase := range evalCases {
		runID := AgentEvalRunID(run.specHash, node.ID, evalCase.ID)
		if recordedRunIDs[runID] {
			continue
		}
		// Only the case id and its input go to the runner, never the expectation or any judge text.
		err := service.dependencies.AgentEvalRunner.RunAgentEval(ctx, run.spec, node, runID, evalCase.ID, evalCase.Input)
		if IsVerifyCancellation(err) {
			return nil, verifyerrors.NewErrVerificationCancelled(err)
		}
		if err != nil {
			service.logger.Warn("agent eval run failed", "node", node.ID, "case_id", evalCase.ID, "error", err)
			return agentEvalProblem(node, sharedmodels.CheckStatusErrorInfra, verifyAssertionAgentEvalInfra, err), nil
		}
		// The runner recorded this run in the event log; keep the listed ids in step with it.
		recordedRunIDs[runID] = true
	}
	return nil, nil
}

// loadAgentEvalCases loads at most maxAgentEvalRunsPerNode visible eval cases of a node, in file order. A missing
// file means no cases; a bad line is unknown (the user's file); any other read error is error_infra (R27).
func (service *verifyService) loadAgentEvalCases(node designmodels.SpecNode) ([]verifymodels.EvalCase, *verifymodels.NodeResult) {
	evalCases, err := service.dependencies.EvalRepository.FindEvalCases(EvalSetPath(node))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var decodeError *verifyrepositories.EvalDecodeError
	if errors.As(err, &decodeError) {
		return nil, agentEvalProblem(node, sharedmodels.CheckStatusUnknown, verifyAssertionAgentEvalCases, err)
	}
	if err != nil {
		return nil, agentEvalProblem(node, sharedmodels.CheckStatusErrorInfra, verifyAssertionAgentEvalInfra, err)
	}
	if len(evalCases) > MaxAgentEvalRunsPerNode {
		evalCases = evalCases[:MaxAgentEvalRunsPerNode]
	}
	return evalCases, nil
}

// recordedAgentEvalRunIDs returns every run id in the event log. The log is listed once per verify run, by the
// first agent node that needs it, and kept on the run; a failed listing is tried again by the next agent node.
// This is strict, like the trajectory check that reads the same log later: that check would stop at a line that cannot
// be read, so stop before the missing evals are paid for. A run whose last event may be missing (its log ends with an
// unfinished line) is not recorded, so it runs again.
func (service *verifyService) recordedAgentEvalRunIDs(run *verifyRun) (map[string]bool, error) {
	if run.recordedRunIDs != nil {
		return run.recordedRunIDs, nil
	}
	recorded, err := readRecordedAgentEvalEvents(service.dependencies.EventRepository)
	if err != nil {
		return nil, err
	}
	runIDs := map[string]bool{}
	for _, event := range recorded.events {
		runIDs[event.RunID] = true
	}
	run.recordedRunIDs = runIDs
	return runIDs, nil
}

// agentEvalProblem is the result of an agent node whose eval runs could not be recorded; it is never pass.
func agentEvalProblem(node designmodels.SpecNode, status sharedmodels.CheckStatus, assertion string, err error) *verifymodels.NodeResult {
	failure := sharedmodels.CheckFailure{Assertion: assertion, Message: err.Error(), NodeID: node.ID}
	return &verifymodels.NodeResult{ID: node.ID, Kind: node.Kind, Status: status, Failures: []sharedmodels.CheckFailure{failure}}
}

// verifyHasBranchNode reports whether any of the nodes is a branch node.
func verifyHasBranchNode(nodes []designmodels.SpecNode) bool {
	for _, node := range nodes {
		if node.Kind == designmodels.NodeKindBranch {
			return true
		}
	}
	return false
}

// verifyNodeLayerStatus is L1's status: the runner's own status combined with every node. L1 with no node at all
// has no evidence and is unknown.
func verifyNodeLayerStatus(runnerStatus sharedmodels.CheckStatus, nodes []verifymodels.NodeResult) sharedmodels.CheckStatus {
	if len(nodes) == 0 {
		return sharedmodels.CheckStatusUnknown
	}
	statuses := []sharedmodels.CheckStatus{runnerStatus}
	for _, node := range nodes {
		statuses = append(statuses, node.Status)
	}
	return shared.CombineCheckStatuses(statuses)
}

// runEdgeLayer is L2 (R13): the S43 edge tests when the spec has a data edge, else skipped and optional.
func (service *verifyService) runEdgeLayer(ctx context.Context, run *verifyRun) error {
	if !shouldVerifyLayerRun(run, verifymodels.LayerL2) {
		return nil
	}
	if run.runtime == shared.RuntimeN8n {
		service.finishVerifyLayer(run, verifymodels.LayerL2, verifymodels.LayerResult{Status: sharedmodels.CheckStatusUnknown, Notes: []string{verifyN8nL2NotChecked}})
		return nil
	}
	if !run.dataEdges {
		service.finishVerifyLayer(run, verifymodels.LayerL2, verifymodels.LayerResult{Status: sharedmodels.CheckStatusSkipped, Notes: []string{VerifyNoteNoDataEdge}})
		return nil
	}
	layer, err := service.dependencies.EdgeTestService.RunEdgeTests(ctx)
	if err != nil {
		layer, err = service.layerFromServiceError(verifymodels.LayerL2, err)
		if err != nil {
			return err
		}
	}
	service.finishVerifyLayer(run, verifymodels.LayerL2, layer)
	return nil
}

// fillBranchNodesFromEdges replaces each provisional branch result with the combined status of the L2 edges that
// start or end at the branch (R25), recomputes L1, and stops the ladder when L1 no longer passes.
func (service *verifyService) fillBranchNodesFromEdges(run *verifyRun) {
	nodeLayer, found := run.layers[verifymodels.LayerL1]
	if !found || run.fastPath || run.runtime == shared.RuntimeN8n {
		return
	}
	edgeResults := run.layers[verifymodels.LayerL2].Edges
	ranWithoutL2 := verifyLayerIndex(run.topLayer) < verifyLayerIndex(verifymodels.LayerL2)
	changed := false
	for index, nodeResult := range nodeLayer.Nodes {
		if nodeResult.Kind != designmodels.NodeKindBranch || nodeResult.Status != sharedmodels.CheckStatusSkipped {
			continue
		}
		specNode, _ := design.FindSpecNode(run.spec, nodeResult.ID)
		nodeLayer.Nodes[index] = CheckNodeThresholds(specNode, branchResultFromEdges(specNode, edgeResults))
		changed = true
	}
	if !changed {
		return
	}
	if ranWithoutL2 {
		nodeLayer.Notes = append(nodeLayer.Notes, verifyBranchNeedsL2Note)
	}
	nodeLayer.Status = verifyNodeLayerStatus(run.nodeLayerStatus, nodeLayer.Nodes)
	// L1 is judged a second time here, now that its branch nodes have their L2 status (R25); the log shows both.
	service.finishVerifyLayer(run, verifymodels.LayerL1, nodeLayer)
}

// branchResultFromEdges combines the L2 edge results whose From or To is the branch node, copying their failures
// with the edge as subject. A branch with no counted edge result is unknown (no_result).
func branchResultFromEdges(node designmodels.SpecNode, edgeResults []verifymodels.EdgeResult) verifymodels.NodeResult {
	statuses := []sharedmodels.CheckStatus{}
	failures := []sharedmodels.CheckFailure{}
	for _, edge := range edgeResults {
		if edge.From != node.ID && edge.To != node.ID {
			continue
		}
		if shared.NormalizeCheckStatus(edge.Status) != sharedmodels.CheckStatusSkipped {
			statuses = append(statuses, edge.Status)
		}
		for _, failure := range edge.Failures {
			failure.Message = edge.From + "->" + edge.To + ": " + failure.Message
			failure.NodeID = node.ID
			failures = append(failures, failure)
		}
	}
	if len(statuses) == 0 {
		return verifyNoResult(node)
	}
	result := verifymodels.NodeResult{ID: node.ID, Kind: node.Kind, Status: shared.CombineCheckStatuses(statuses)}
	if len(failures) > 0 {
		result.Failures = limitVerifyFailures(failures)
	}
	return result
}

// runSimulationLayer is L3 (R14, D12): the default simulation, a week with faults and seed 1.
func (service *verifyService) runSimulationLayer(ctx context.Context, run *verifyRun) error {
	if !shouldVerifyLayerRun(run, verifymodels.LayerL3) {
		return nil
	}
	simulateRequest := requests.SimulateRequest{Window: requests.DefaultSimulationWindow, Faults: true, Seed: simulate.DefaultSimulationSeed}
	layer, simulationRunID, err := service.dependencies.SimulationService.Simulate(ctx, simulateRequest)
	if err != nil {
		layer, err = service.layerFromServiceError(verifymodels.LayerL3, err)
		if err != nil {
			return err
		}
	}
	run.simulationRunID = simulationRunID
	service.finishVerifyLayer(run, verifymodels.LayerL3, layer)
	return nil
}

// runIntentLayer is L4 (R14, D13): the holistic judge first, then the traceability matrix scored from the L1,
// L3 and judge layers. The matrix's layer becomes L4.
func (service *verifyService) runIntentLayer(ctx context.Context, run *verifyRun) error {
	if !shouldVerifyLayerRun(run, verifymodels.LayerL4) {
		return nil
	}
	judgeOutcome, err := service.dependencies.HolisticJudgeService.JudgeSimulation(ctx, run.simulationRunID)
	if err != nil {
		judgeOutcome = types.HolisticJudgeOutcome{}
		judgeOutcome.Layer, err = service.layerFromServiceError(verifymodels.LayerL4, err)
		if err != nil {
			return err
		}
	}
	nodeLayer := run.layers[verifymodels.LayerL1]
	simulationLayer := run.layers[verifymodels.LayerL3]
	evidence := types.TraceabilityEvidence{NodeTests: &nodeLayer, Simulation: &simulationLayer, Judge: &judgeOutcome.Layer,
		SimulationTestsNodes: run.runtime == shared.RuntimeN8n}
	traceabilityOutcome, err := service.dependencies.TraceabilityService.ScoreMatrix(ctx, evidence)
	intentLayer := traceabilityOutcome.Layer
	if err != nil {
		intentLayer, err = service.layerFromServiceError(verifymodels.LayerL4, err)
		if err != nil {
			return err
		}
	}
	intentLayer.JudgeHumanAgreement = judgeOutcome.Layer.JudgeHumanAgreement
	run.judgeFellBack = judgeOutcome.FellBack
	service.finishVerifyLayer(run, verifymodels.LayerL4, intentLayer)
	return nil
}

// buildVerifyReport builds the report of the run: header, layers, mandatory layers, cost, run notes and the
// verdict (R17, R18).
func (service *verifyService) buildVerifyReport(run *verifyRun) *verifymodels.VerifyReport {
	report := &verifymodels.VerifyReport{
		SchemaVersion:   verifymodels.CurrentVerifyReportSchemaVersion,
		Workflow:        run.spec.ID,
		Target:          run.intent.Target,
		SpecHash:        run.specHash,
		MandatoryLayers: mandatoryVerifyLayersForRun(run),
		Layers:          run.layers,
		Cost:            service.verifyCost(run),
		CreatedAt:       service.dependencies.Clock().UTC(),
		JudgeFellBack:   run.judgeFellBack || anyNodeJudgeFellBack(run.layers[verifymodels.LayerL1]),
	}
	if program, productError := shared.ProductProgramFor(run.intent.Target); productError == nil {
		testedFolder, testStatus := verifyTestedProduct(run, program)
		report.TestedFolder, report.TestStatus = testedFolder, testStatus
		if testedFolder != "" {
			run.runNotes = append(run.runNotes, "tested folder: "+testedFolder+" ("+testStatus+")")
		}
	}
	if service.dependencies.HTMLWriter == nil {
		run.runNotes = append(run.runNotes, verifyNoHTMLWriterNote)
	}
	lintLayer := report.Layers[verifymodels.LayerL0]
	lintLayer.Notes = append(lintLayer.Notes, run.runNotes...)
	report.Layers[verifymodels.LayerL0] = lintLayer
	report.Verdict = shared.AggregateVerdict(report.Layers, report.MandatoryLayers)
	return report
}

// verifyTestedProduct returns the tested folder and status for the report. For n8n the product counts as tested only
// when the L3 n8n container check passed; unknown (container unavailable) or failed checks leave both empty.
func verifyTestedProduct(run *verifyRun, program shared.ProductProgram) (string, string) {
	if program.Status == shared.TestStatusConverted {
		// Until slices 19 to 22 finish these frameworks, verify keeps testing today's TypeScript product.
		return "src", program.Status
	}
	if program.Runtime == shared.RuntimeN8n && !n8nContainerCheckPassed(run.layers[verifymodels.LayerL3]) {
		return "", ""
	}
	return program.TestedFolder, program.Status
}

// n8nContainerCheckPassed reports whether the L3 n8n container check ledger row says passed.
func n8nContainerCheckPassed(layer verifymodels.LayerResult) bool {
	if layer.Simulation == nil {
		return false
	}
	return layer.Simulation.Ledger[verifyN8nCheckLedgerKey] == simulate.N8nCheckPassed
}

// verifyCost reads the build cost (full runs only) and projects the monthly run cost. A cost that cannot be read
// stays 0 and adds a note; it never changes the verdict.
func (service *verifyService) verifyCost(run *verifyRun) verifymodels.ReportCost {
	cost := verifymodels.ReportCost{}
	if run.request.IsFullRun() {
		state, err := service.dependencies.PhaseService.CurrentState()
		if err != nil {
			service.logger.Warn("build cost unavailable", "error", err)
			run.runNotes = append(run.runNotes, verifyBuildCostUnavailable+err.Error())
		} else if state != nil {
			cost.BuildUSD = state.BuildCostUSD
			cost.BuildUnknownCostTokens = state.UnknownCostTokens
			cost.CostQuality = state.CostQuality
			cost.LegacyBuildUSD = state.LegacyBuildCostUSD
		}
	}
	projection, err := service.dependencies.CostService.ProjectMonthlyCost(run.spec, run.intent)
	if err != nil {
		service.logger.Warn("cost projection unavailable", "error", err)
		run.runNotes = append(run.runNotes, verifyCostUnavailableNote+err.Error())
		return cost
	}
	cost.ProjectedRunUSDMonth = projection.TotalUSDPerMonth
	return cost
}

// anyNodeJudgeFellBack reports whether an L1 node says its judge fell back (metric judge_fell_back = "true").
func anyNodeJudgeFellBack(nodeLayer verifymodels.LayerResult) bool {
	for _, node := range nodeLayer.Nodes {
		if node.Metrics[verifyJudgeFellBackMetric] == verifyJudgeFellBackValue {
			return true
		}
	}
	return false
}

// saveVerifyReport saves the JSON report, then writes the HTML page when a writer is configured (R19).
// When only the HTML write fails, the outcome still holds the saved report and its path.
func (service *verifyService) saveVerifyReport(report *verifymodels.VerifyReport) (types.VerifyOutcome, error) {
	reportPath, err := service.dependencies.ReportRepository.SaveReport(report)
	if err != nil {
		service.logger.Error("could not save the verify report", "error", err)
		return types.VerifyOutcome{}, monitorerrors.NewErrSavingReport(err)
	}
	outcome := types.VerifyOutcome{Report: report, ReportPath: reportPath}
	if service.dependencies.HTMLWriter == nil {
		return outcome, nil
	}
	htmlReportPath, err := service.dependencies.HTMLWriter.WriteHTMLReport(report)
	if err != nil {
		service.logger.Error("could not write the verify HTML page", "report_path", reportPath, "error", err)
		return outcome, verifyerrors.NewErrWritingVerifyHTML(reportPath, err)
	}
	outcome.HTMLReportPath = htmlReportPath
	return outcome, nil
}

// recordVerifyGate moves the verify phase after a full run (R20): a passing verdict approves verify_thresholds and
// completes the phase; any other verdict blocks it. A partial run never touches the phase (D04).
func (service *verifyService) recordVerifyGate(ctx context.Context, run *verifyRun, outcome *types.VerifyOutcome) error {
	changeService := service.dependencies.FrameworkChangeService
	if !run.request.IsFullRun() {
		return intake.GuardStage(ctx, changeService, nil, intake.FrameworkStageVerify, intake.FrameworkCheckEnd)
	}
	phaseService := service.dependencies.PhaseService
	verdict := outcome.Report.Verdict
	if verdict != verifymodels.VerdictPass && verdict != verifymodels.VerdictPassWithWarnings {
		if err := intake.GuardStage(ctx, changeService, nil, intake.FrameworkStageVerify, intake.FrameworkCheckEnd); err != nil {
			return err
		}
		err := phaseService.BlockPhase(sharedmodels.PhaseVerify, verdict+": see "+outcome.ReportPath)
		service.logPhaseError("could not block the verify phase", err)
		return err
	}
	gate := sharedmodels.GateRecord{
		Gate:      sharedmodels.GateVerifyThresholds,
		Decision:  sharedmodels.GateDecisionApproved,
		DecidedBy: sharedmodels.GateDeciderVerifier,
		DecidedAt: outcome.Report.CreatedAt,
		Note:      outcome.ReportPath,
	}
	if err := phaseService.RecordGate(gate); err != nil {
		service.logPhaseError("could not record the verify gate", err)
		return err
	}
	outcome.GateRecorded = true
	err := phaseService.CompletePhase(sharedmodels.PhaseVerify)
	service.logPhaseError("could not complete the verify phase", err)
	return err
}

// logPhaseError logs a failed phase call; a nil error logs nothing.
func (service *verifyService) logPhaseError(message string, err error) {
	if err != nil {
		service.logger.Error(message, "error", err)
	}
}
