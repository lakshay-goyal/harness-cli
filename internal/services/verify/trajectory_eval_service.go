package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Limits and names of the trajectory eval (spec S41 §4.1).
const (
	MaxIdenticalToolCalls   = 2 // the third identical call fails
	SegmentToolCalls        = 20
	SegmentContextToolCalls = 2
	MaxJudgedStepTextLength = 2000 // characters per step text in judge materials
	MaxTrajectoryJudgeTries = 2    // first try plus one retry
	MaxTrajectoryFailures   = 20
	RecoverFromErrorSubgoal = "recover_from_error"
	NoSubgoal               = "none"
)

// Step kinds (the S07 event types a trajectory keeps).
const (
	TrajectoryStepToolCall      = eventadapters.EventTypeToolCall
	TrajectoryStepToolResult    = eventadapters.EventTypeToolResult
	TrajectoryStepAssistantText = eventadapters.EventTypeAssistantText
)

// trajectoryNodeKind is the only node kind this service evaluates.
const trajectoryNodeKind = designmodels.NodeKindAgent

// trajectoryJudgeRunIDPrefix starts every judge run id of this service.
const trajectoryJudgeRunIDPrefix = "traj-"

// trajectoryJudgeRunIDHexLength is how many hex characters of the hash the judge run id keeps.
const trajectoryJudgeRunIDHexLength = 12

// noTrajectorySource is the source that has nothing to give.
type noTrajectorySource struct{}

// NewNoTrajectorySource returns a source with no trajectories (fail closed until a real source is wired).
func NewNoTrajectorySource() types.AgentTrajectorySource {
	return noTrajectorySource{}
}

// CollectTrajectories returns no trajectories and no error, so the eval result is unknown.
func (source noTrajectorySource) CollectTrajectories(ctx context.Context, spec *designmodels.WorkflowSpec, node designmodels.SpecNode) ([]types.AgentTrajectory, error) {
	return nil, nil
}

// trajectoryEvalService is the implementation of TrajectoryEvalService.
type trajectoryEvalService struct {
	specService      types.SpecService
	intentRepository types.IntentRepository
	trajectorySource types.AgentTrajectorySource
	judge            types.JudgeAdapter
	promptContext    types.JudgePromptContext
	logger           *slog.Logger
}

// NewTrajectoryEvalService builds the service.
func NewTrajectoryEvalService(specService types.SpecService, intentRepository types.IntentRepository,
	trajectorySource types.AgentTrajectorySource, judge types.JudgeAdapter, logger *slog.Logger,
	contexts ...types.JudgePromptContext) types.TrajectoryEvalService {
	var promptContext types.JudgePromptContext
	if len(contexts) > 0 {
		promptContext = contexts[0]
	}
	return &trajectoryEvalService{
		specService:      specService,
		intentRepository: intentRepository,
		trajectorySource: trajectorySource,
		judge:            judge,
		promptContext:    promptContext,
		logger:           logger,
	}
}

// EvaluateAgentNode runs the trajectory checks of one agent node and returns its L1 result.
func (service *trajectoryEvalService) EvaluateAgentNode(ctx context.Context, nodeID string) (verifymodels.NodeResult, error) {
	// 1. Check the node id before reading anything.
	if err := guardTrajectoryNodeIdentifier(nodeID); err != nil {
		return verifymodels.NodeResult{}, err
	}
	// 2. Load the spec and find the agent node.
	spec, err := service.specService.GetSpec("")
	if err != nil {
		return verifymodels.NodeResult{}, err
	}
	node, err := guardAgentNode(spec, nodeID)
	if err != nil {
		return verifymodels.NodeResult{}, err
	}
	// 3. Load the intent (its success criteria become subgoals).
	intent, err := service.loadIntentForTrajectories()
	if err != nil {
		return verifymodels.NodeResult{}, err
	}
	// 4. Ask the source for the recorded runs, exactly once.
	trajectories, err := service.trajectorySource.CollectTrajectories(ctx, spec, node)
	if err != nil {
		return service.resultForSourceError(ctx, node, err)
	}
	if len(trajectories) == 0 {
		return trajectoryNodeResult(node, sharedmodels.CheckStatusUnknown, nil, noAgentTestRunsText(node), trajectoryAssertionTrajectories), nil
	}
	// 5. Check every run: cheap checks first, then the judge for runs that passed them.
	subgoals := SubgoalsFor(node, spec, intent)
	evaluations := []trajectoryEvaluation{}
	for _, trajectory := range trajectories {
		evaluation, err := service.evaluateTrajectory(ctx, node, subgoals, trajectory)
		if err != nil {
			return verifymodels.NodeResult{}, err
		}
		evaluations = append(evaluations, evaluation)
	}
	// A cancel that arrives while no run needed the judge must still stop the eval (R18).
	if ctx.Err() != nil {
		return verifymodels.NodeResult{}, verifyerrors.NewErrTrajectoryEvalCancelled(node.ID, ctx.Err())
	}
	// 6. Turn the counts into rates, check the thresholds and set the status.
	return service.buildNodeResult(node, evaluations), nil
}

// noAgentTestRunsText says in plain words which file holds the step's test cases and what to add to it.
func noAgentTestRunsText(node designmodels.SpecNode) string {
	return fmt.Sprintf("the agent step %q has no recorded test run, because it has no test cases or they could not run. "+
		"Add one line per test case to %s in the project folder, for example "+
		`{"id":"golden-01","input":{"<input name>":"<example value>"},"expectation":"what a good answer does"}`+", then verify again",
		node.ID, EvalSetPath(node))
}

// resultForSourceError returns a cancel error, or an error_infra result when the source failed for another reason (R04).
func (service *trajectoryEvalService) resultForSourceError(ctx context.Context, node designmodels.SpecNode, sourceError error) (verifymodels.NodeResult, error) {
	if trajectoryErrorIsCancel(ctx, sourceError) {
		return verifymodels.NodeResult{}, verifyerrors.NewErrTrajectoryEvalCancelled(node.ID, sourceError)
	}
	service.logger.Error("the trajectory source failed", "node", node.ID, "error", sourceError)
	message := fmt.Sprintf("the trajectory source failed: %q", sourceError.Error())
	return trajectoryNodeResult(node, sharedmodels.CheckStatusErrorInfra, nil, message, trajectoryAssertionTrajectorySource), nil
}

// trajectoryNodeResult builds a result with one failure and no metrics.
func trajectoryNodeResult(node designmodels.SpecNode, status sharedmodels.CheckStatus, metrics map[string]string, message string, assertion string) verifymodels.NodeResult {
	failure := sharedmodels.CheckFailure{Assertion: assertion, Message: message, NodeID: node.ID}
	return verifymodels.NodeResult{ID: node.ID, Kind: trajectoryNodeKind, Status: status, Metrics: metrics, Failures: []sharedmodels.CheckFailure{failure}}
}

// trajectoryEvaluation is everything learned about one trajectory.
type trajectoryEvaluation struct {
	RunID                  string
	Infra                  bool
	Failures               []sharedmodels.CheckFailure
	AllowlistOK            bool
	StepCapOK              bool
	NoRepeatedCalls        bool
	OutcomeStatus          sharedmodels.CheckStatus
	ToolCalls              int
	AttributionInfra       bool // the judge could not give a usable verdict
	UsefulCalls            int
	WasteCalls             int
	JudgeCostUSD           float64
	JudgeUnknownCostTokens int
	JudgeCostQuality       sharedmodels.CostQuality
	JudgeFellBack          bool
}

// evaluateTrajectory runs the checks of one run. It returns an error only when the eval was cancelled.
func (service *trajectoryEvalService) evaluateTrajectory(ctx context.Context, node designmodels.SpecNode, subgoals []types.Subgoal, trajectory types.AgentTrajectory) (trajectoryEvaluation, error) {
	evaluation := trajectoryEvaluation{RunID: trajectory.RunID, ToolCalls: countTrajectoryToolCalls(trajectory)}

	// A run that could not be recorded is infra: no check runs on it.
	if trajectoryIsInfra(trajectory) {
		evaluation.Infra = true
		evaluation.Failures = []sharedmodels.CheckFailure{{Assertion: trajectoryAssertionInfra, Message: trajectoryInfraReason(trajectory)}}
		return evaluation, nil
	}

	// Cheap deterministic checks first (R07 to R09).
	allowlistFailures := CheckToolAllowlist(trajectory, node.Tools)
	stepCapFailures := CheckStepCap(trajectory, node.StepCap)
	repeatedFailures := CheckRepeatedToolCalls(trajectory)
	evaluation.AllowlistOK = len(allowlistFailures) == 0
	evaluation.StepCapOK = len(stepCapFailures) == 0
	evaluation.NoRepeatedCalls = len(repeatedFailures) == 0
	evaluation.Failures = append(evaluation.Failures, allowlistFailures...)
	evaluation.Failures = append(evaluation.Failures, stepCapFailures...)
	evaluation.Failures = append(evaluation.Failures, repeatedFailures...)

	// The outcome comes only from the final state checks (R10).
	outcomeStatus, outcomeFailures := CheckOutcome(trajectory)
	evaluation.OutcomeStatus = outcomeStatus
	evaluation.Failures = append(evaluation.Failures, outcomeFailures...)

	// The judge only sees runs that passed the cheap checks (D08).
	if !trajectoryNeedsJudging(evaluation, subgoals) {
		return evaluation, nil
	}
	if err := service.judgeTrajectory(ctx, node, subgoals, trajectory, &evaluation); err != nil {
		return trajectoryEvaluation{}, err
	}
	return evaluation, nil
}

// judgeTrajectory judges the tool calls of one run, segment by segment, and fills in the useful and waste counts (R12 to R14).
func (service *trajectoryEvalService) judgeTrajectory(ctx context.Context, node designmodels.SpecNode, subgoals []types.Subgoal, trajectory types.AgentTrajectory, evaluation *trajectoryEvaluation) error {
	segments := SegmentToolCallIndexes(trajectory)
	judgedFailures := []sharedmodels.CheckFailure{}
	usefulCalls := 0
	wasteCalls := 0

	for segmentNumber, segment := range segments {
		if ctx.Err() != nil {
			return verifyerrors.NewErrTrajectoryEvalCancelled(node.ID, ctx.Err())
		}
		materials := buildTrajectoryMaterials(node, subgoals, trajectory, segments, segmentNumber)
		answers, judgeError := service.judgeSegmentWithRetry(ctx, node, subgoals, trajectory, segment, segmentNumber, materials, evaluation)
		if judgeError != nil {
			if trajectoryErrorIsCancel(ctx, judgeError) {
				return verifyerrors.NewErrTrajectoryEvalCancelled(node.ID, judgeError)
			}
			return service.markAttributionInfra(trajectory, evaluation, judgeError)
		}
		for _, stepIndex := range segment {
			answer := answers[stepIndex]
			if answer.SubgoalID != NoSubgoal {
				usefulCalls++
				continue
			}
			wasteCalls++
			judgedFailures = append(judgedFailures, buildWasteFailure(trajectory, stepIndex, answer.Reason))
		}
	}

	evaluation.UsefulCalls = usefulCalls
	evaluation.WasteCalls = wasteCalls
	evaluation.Failures = append(evaluation.Failures, judgedFailures...)
	return nil
}

// markAttributionInfra records that the judge failed for this run. The deterministic results stay (R13).
func (service *trajectoryEvalService) markAttributionInfra(trajectory types.AgentTrajectory, evaluation *trajectoryEvaluation, judgeError error) error {
	service.logger.Warn("the judge gave no usable verdict", "run", trajectory.RunID, "error", judgeError)
	evaluation.AttributionInfra = true
	message := fmt.Sprintf("run %s: the judge gave no usable verdict: %q", trajectory.RunID, judgeError.Error())
	evaluation.Failures = append(evaluation.Failures, sharedmodels.CheckFailure{Assertion: trajectoryAssertionAttribution, Message: message})
	return nil
}

// buildWasteFailure writes the failure of one tool call that served no subgoal.
func buildWasteFailure(trajectory types.AgentTrajectory, stepIndex int, reason string) sharedmodels.CheckFailure {
	message := fmt.Sprintf("run %s step %d: the call served no subgoal: %q", trajectory.RunID, stepIndex, reason)
	return sharedmodels.CheckFailure{Assertion: trajectoryAssertionWasteStep, Message: message}
}

// judgeSegmentWithRetry asks the judge about one segment, retrying once on a bad answer (R13).
// It adds the cost of every attempt to the evaluation. A cancel is returned at once and never retried.
func (service *trajectoryEvalService) judgeSegmentWithRetry(ctx context.Context, node designmodels.SpecNode, subgoals []types.Subgoal, trajectory types.AgentTrajectory,
	segment []int, segmentNumber int, materials trajectoryJudgeMaterials, evaluation *trajectoryEvaluation) (map[int]trajectoryVerdictStep, error) {
	materialsJSON, err := json.Marshal(materials)
	if err != nil {
		return nil, verifyerrors.NewErrTrajectoryVerdictInvalid(fmt.Sprintf("could not encode the judge materials: %s", err))
	}

	var lastError error
	for attempt := 1; attempt <= MaxTrajectoryJudgeTries; attempt++ {
		request := types.JudgeRequest{
			RunID:            trajectoryJudgeRunID(node.ID, trajectory.RunID, segmentNumber, attempt),
			RubricText:       string(assets.SubgoalAttributionRubricMarkdown),
			MaterialsJSON:    materialsJSON,
			OutputSchemaJSON: assets.TrajectoryVerdictSchemaJSON,
			Role:             types.ModelRoleTrajectoryEval,
		}
		request.TaskCard, request.ThinkingLevel = shared.JudgeCallPrompt(service.promptContext, shared.ThinkingTaskReviewDesign,
			"review_design: judge whether each tool call serves the request", "Judge the trajectory of node "+node.ID+".",
			"rewriting the request or running tools", "a call that serves no requirement", "JSON with the step verdicts")
		result, judgeError := service.judge.Judge(ctx, request)
		if judgeError != nil {
			if trajectoryErrorIsCancel(ctx, judgeError) {
				return nil, judgeError
			}
			lastError = judgeError
			continue
		}
		evaluation.JudgeCostUSD += result.Usage.CostUSD
		evaluation.JudgeUnknownCostTokens += shared.UnknownCostTokensOf(result.Usage)
		evaluation.JudgeCostQuality = shared.MergeCostQuality(evaluation.JudgeCostQuality, shared.CostQualityOf(result.Usage))
		evaluation.JudgeFellBack = evaluation.JudgeFellBack || result.FellBack

		answers, verdictError := guardVerdictMatchesSegment(result.VerdictJSON, segment, subgoals)
		if verdictError != nil {
			lastError = verdictError
			continue
		}
		return answers, nil
	}
	return nil, lastError
}

// trajectoryJudgeRunID makes a fresh judge run id for each node, run, segment and attempt.
func trajectoryJudgeRunID(nodeID string, runID string, segmentNumber int, attempt int) string {
	hashInput := fmt.Sprintf("%s/%s/%d/%d", nodeID, runID, segmentNumber, attempt)
	hashBytes := sha256.Sum256([]byte(hashInput))
	return trajectoryJudgeRunIDPrefix + hex.EncodeToString(hashBytes[:])[:trajectoryJudgeRunIDHexLength]
}

// trajectoryJudgeStep is one tool call, with its result, as the judge sees it.
type trajectoryJudgeStep struct {
	Index    int             `json:"index"`
	ToolName string          `json:"tool_name"`
	Input    json.RawMessage `json:"input"`
	Result   string          `json:"result"`
	IsError  bool            `json:"is_error"`
}

// trajectoryJudgeMaterials is what the judge gets for one segment.
type trajectoryJudgeMaterials struct {
	NodeID       string                `json:"node_id"`
	Subgoals     []types.Subgoal       `json:"subgoals"`
	ContextSteps []trajectoryJudgeStep `json:"context_steps"`
	Steps        []trajectoryJudgeStep `json:"steps"`
}

// buildTrajectoryMaterials builds the judge materials of one segment: its steps plus the two calls before it as context.
func buildTrajectoryMaterials(node designmodels.SpecNode, subgoals []types.Subgoal, trajectory types.AgentTrajectory, segments [][]int, segmentNumber int) trajectoryJudgeMaterials {
	materials := trajectoryJudgeMaterials{NodeID: node.ID, Subgoals: subgoals, ContextSteps: []trajectoryJudgeStep{}, Steps: []trajectoryJudgeStep{}}

	allCallIndexes := []int{}
	for _, segment := range segments {
		allCallIndexes = append(allCallIndexes, segment...)
	}
	segmentStart := segmentNumber * SegmentToolCalls
	contextStart := segmentStart - SegmentContextToolCalls
	if contextStart < 0 {
		contextStart = 0
	}

	for _, callIndex := range allCallIndexes[contextStart:segmentStart] {
		materials.ContextSteps = append(materials.ContextSteps, trajectoryJudgeStepFor(trajectory, callIndex))
	}
	for _, callIndex := range segments[segmentNumber] {
		materials.Steps = append(materials.Steps, trajectoryJudgeStepFor(trajectory, callIndex))
	}
	return materials
}

// trajectoryJudgeStepFor finds the tool call with this step index and its result.
func trajectoryJudgeStepFor(trajectory types.AgentTrajectory, callIndex int) trajectoryJudgeStep {
	judgeStep := trajectoryJudgeStep{Index: callIndex}
	var callStep types.TrajectoryStep
	for _, step := range trajectory.Steps {
		if step.Kind == TrajectoryStepToolCall && step.Index == callIndex {
			callStep = step
			break
		}
	}
	judgeStep.ToolName = callStep.ToolName
	judgeStep.Input = trajectoryJudgeInput(callStep.Input)

	if callStep.ToolUseID == "" {
		return judgeStep // a call with no tool_use_id cannot be matched to a result (D??)
	}
	for _, step := range trajectory.Steps {
		if step.Kind == TrajectoryStepToolResult && step.ToolUseID == callStep.ToolUseID {
			judgeStep.Result = cutTrajectoryText(step.Text)
			judgeStep.IsError = step.IsError
			break
		}
	}
	return judgeStep
}

// trajectoryJudgeInput returns the tool input as JSON for the materials. Input that is not JSON, or is too long, goes in as a cut string.
func trajectoryJudgeInput(input json.RawMessage) json.RawMessage {
	canonicalInput := CanonicalToolInput(input)
	if json.Valid([]byte(canonicalInput)) && len([]rune(canonicalInput)) <= MaxJudgedStepTextLength {
		return json.RawMessage(canonicalInput)
	}
	encodedText, err := json.Marshal(cutTrajectoryText(canonicalInput))
	if err != nil {
		return json.RawMessage(`""`)
	}
	return json.RawMessage(encodedText)
}

// cutTrajectoryText cuts a text to MaxJudgedStepTextLength characters (runes, never half a character).
func cutTrajectoryText(text string) string {
	characters := []rune(text)
	if len(characters) <= MaxJudgedStepTextLength {
		return text
	}
	return string(characters[:MaxJudgedStepTextLength])
}

// buildNodeResult turns the evaluations into metrics, threshold statuses and the node result (R15 to R17).
func (service *trajectoryEvalService) buildNodeResult(node designmodels.SpecNode, evaluations []trajectoryEvaluation) verifymodels.NodeResult {
	totals := countTrajectoryTotals(evaluations)
	rateCounts := trajectoryRateCountsFor(evaluations)

	statuses := []sharedmodels.CheckStatus{}
	failures := []sharedmodels.CheckFailure{}
	for _, evaluation := range evaluations {
		failures = append(failures, evaluation.Failures...)
	}
	for _, rateName := range trajectoryThresholdNames {
		threshold := service.trajectoryThresholdFor(node, rateName)
		counts := rateCounts[rateName]
		status := decideThresholdStatus(counts, threshold)
		statuses = append(statuses, status)
		if status != sharedmodels.CheckStatusPass {
			message := fmt.Sprintf("%s is %s: rate %s against threshold %.2f", rateName, status, formatTrajectoryRate(counts.Passed, counts.Total), threshold)
			failures = append(failures, sharedmodels.CheckFailure{Assertion: trajectoryAssertionThreshold, Message: message})
		}
	}
	for _, unmeasuredName := range trajectoryUnmeasuredThresholdNames(node) {
		statuses = append(statuses, sharedmodels.CheckStatusUnknown)
		message := fmt.Sprintf("threshold %q is not measured for agent nodes", unmeasuredName)
		failures = append(failures, sharedmodels.CheckFailure{Assertion: trajectoryAssertionThreshold, Message: message})
	}

	return verifymodels.NodeResult{
		ID:       node.ID,
		Kind:     trajectoryNodeKind,
		Status:   shared.CombineCheckStatuses(statuses),
		Metrics:  buildTrajectoryMetrics(totals, rateCounts),
		Failures: limitTrajectoryFailures(node.ID, failures),
	}
}

// limitTrajectoryFailures keeps the first MaxTrajectoryFailures failures and sets their node id.
func limitTrajectoryFailures(nodeID string, failures []sharedmodels.CheckFailure) []sharedmodels.CheckFailure {
	if len(failures) > MaxTrajectoryFailures {
		failures = failures[:MaxTrajectoryFailures]
	}
	for position := range failures {
		failures[position].NodeID = nodeID
	}
	return failures
}

// trajectoryTotals are the plain counts over all trajectories.
type trajectoryTotals struct {
	Trajectories           int
	Infra                  int
	ToolCalls              int
	WasteSteps             int
	JudgeCostUSD           float64
	JudgeUnknownCostTokens int
	JudgeCostQuality       sharedmodels.CostQuality
	JudgeFellBack          bool
}

// countTrajectoryTotals adds up the counts. Tool calls count only runs that are not infra.
func countTrajectoryTotals(evaluations []trajectoryEvaluation) trajectoryTotals {
	totals := trajectoryTotals{Trajectories: len(evaluations)}
	for _, evaluation := range evaluations {
		totals.JudgeCostUSD += evaluation.JudgeCostUSD
		totals.JudgeUnknownCostTokens += evaluation.JudgeUnknownCostTokens
		totals.JudgeCostQuality = shared.MergeCostQuality(totals.JudgeCostQuality, evaluation.JudgeCostQuality)
		totals.JudgeFellBack = totals.JudgeFellBack || evaluation.JudgeFellBack
		if evaluation.Infra {
			totals.Infra++
			continue
		}
		totals.ToolCalls += evaluation.ToolCalls
		totals.WasteSteps += evaluation.WasteCalls
	}
	return totals
}

// trajectoryRateCountsFor counts, for each rate, what passed over the non-infra trajectories (R15).
func trajectoryRateCountsFor(evaluations []trajectoryEvaluation) map[string]trajectoryRateCounts {
	allowlist := trajectoryRateCounts{}
	stepCap := trajectoryRateCounts{}
	repeats := trajectoryRateCounts{}
	outcome := trajectoryRateCounts{}
	useful := trajectoryRateCounts{}

	for _, evaluation := range evaluations {
		if evaluation.Infra {
			addInfraToRate(&allowlist, 1)
			addInfraToRate(&stepCap, 1)
			addInfraToRate(&repeats, 1)
			addInfraToRate(&outcome, 1)
			addInfraToRate(&useful, evaluation.ToolCalls)
			continue
		}
		addEvaluationToRate(&allowlist, evaluation.AllowlistOK)
		addEvaluationToRate(&stepCap, evaluation.StepCapOK)
		addEvaluationToRate(&repeats, evaluation.NoRepeatedCalls)
		addOutcomeToRate(&outcome, evaluation.OutcomeStatus)
		addUsefulToRate(&useful, evaluation)
	}

	return map[string]trajectoryRateCounts{
		trajectoryRateAllowlistOK:     allowlist,
		trajectoryRateStepCapOK:       stepCap,
		trajectoryRateNoRepeatedCalls: repeats,
		trajectoryRateOutcomePass:     outcome,
		trajectoryRateUsefulSteps:     useful,
	}
}

// addInfraToRate counts one infra trajectory in a rate, with the given weight.
func addInfraToRate(counts *trajectoryRateCounts, weight int) {
	counts.InfraItems += weight
	counts.InfraPresent = true
}

// addEvaluationToRate counts one non-infra trajectory in a yes-or-no rate.
func addEvaluationToRate(counts *trajectoryRateCounts, passed bool) {
	counts.Total++
	if passed {
		counts.Passed++
	}
}

// addOutcomeToRate counts one trajectory in outcome_pass. An unchecked outcome counts as not passing but may still pass.
func addOutcomeToRate(counts *trajectoryRateCounts, outcomeStatus sharedmodels.CheckStatus) {
	counts.Total++
	if outcomeStatus == sharedmodels.CheckStatusPass {
		counts.Passed++
	}
	if outcomeStatus == sharedmodels.CheckStatusUnknown {
		counts.UnknownItems++
	}
}

// addUsefulToRate counts the judged tool calls of one trajectory in useful_steps.
// A trajectory whose attribution failed is infra for this rate, weighted by its tool calls.
func addUsefulToRate(counts *trajectoryRateCounts, evaluation trajectoryEvaluation) {
	if evaluation.AttributionInfra {
		counts.InfraItems += evaluation.ToolCalls
		counts.InfraPresent = true
		return
	}
	counts.Passed += evaluation.UsefulCalls
	counts.Total += evaluation.UsefulCalls + evaluation.WasteCalls
}

// formatTrajectoryRate writes passed/total with two decimals, or "n/a" when nothing was counted.
func formatTrajectoryRate(passed int, total int) string {
	if total == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.2f", float64(passed)/float64(total))
}

// buildTrajectoryMetrics writes the metrics map of the node result (§4.4).
func buildTrajectoryMetrics(totals trajectoryTotals, rateCounts map[string]trajectoryRateCounts) map[string]string {
	metrics := map[string]string{}
	for _, rateName := range trajectoryThresholdNames {
		counts := rateCounts[rateName]
		metrics[rateName] = formatTrajectoryRate(counts.Passed, counts.Total)
	}
	metrics["trajectories"] = fmt.Sprintf("%d", totals.Trajectories)
	metrics["infra_trajectories"] = fmt.Sprintf("%d", totals.Infra)
	metrics["tool_calls"] = fmt.Sprintf("%d", totals.ToolCalls)
	metrics["waste_steps"] = fmt.Sprintf("%d", totals.WasteSteps)
	metrics["judge_cost_usd"] = judgeCostMetric(totals.JudgeCostUSD, totals.JudgeUnknownCostTokens, totals.JudgeCostQuality)
	metrics["judge_fell_back"] = fmt.Sprintf("%t", totals.JudgeFellBack)
	return metrics
}

// loadIntentForTrajectories reads intent.yaml. A missing file is "input missing"; any other failure is logged and wrapped (R03).
func (service *trajectoryEvalService) loadIntentForTrajectories() (*intakemodels.IntentContract, error) {
	intent, err := service.intentRepository.FindIntent()
	if err == nil {
		return intent, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, verifyerrors.NewErrTrajectoryInputMissing("intent.yaml")
	}
	service.logger.Error("could not read the trajectory eval inputs", "file", "intent.yaml", "error", err)
	return nil, verifyerrors.NewErrLoadingTrajectoryInputs(err)
}

// trajectoryThresholdFor returns the threshold of one rate: the node's value or the default.
// allowlist_ok and step_cap_ok are always 1.0; a different node value is ignored and logged at warn level (R16).
func (service *trajectoryEvalService) trajectoryThresholdFor(node designmodels.SpecNode, rateName string) float64 {
	nodeValue, nodeSetIt := node.Verify.Thresholds[rateName]

	switch rateName {
	case trajectoryRateAllowlistOK, trajectoryRateStepCapOK:
		if nodeSetIt && nodeValue != trajectorySafetyThreshold {
			service.logger.Warn("a node threshold for a safety bound is ignored", "node", node.ID, "threshold", rateName, "value", nodeValue)
		}
		return trajectorySafetyThreshold
	case trajectoryRateNoRepeatedCalls:
		return trajectoryValueOrDefault(nodeValue, nodeSetIt, trajectoryDefaultRepeatedThreshold)
	case trajectoryRateOutcomePass:
		return trajectoryValueOrDefault(nodeValue, nodeSetIt, trajectoryDefaultOutcomeThreshold)
	}
	return trajectoryValueOrDefault(nodeValue, nodeSetIt, trajectoryDefaultUsefulThreshold)
}

// trajectoryValueOrDefault returns the node's value when it set one, else the default.
func trajectoryValueOrDefault(nodeValue float64, nodeSetIt bool, defaultValue float64) float64 {
	if nodeSetIt {
		return nodeValue
	}
	return defaultValue
}

// trajectoryUnmeasuredThresholdNames returns the threshold keys of the node Forge does not measure, sorted.
func trajectoryUnmeasuredThresholdNames(node designmodels.SpecNode) []string {
	unmeasuredNames := []string{}
	for thresholdName := range node.Verify.Thresholds {
		if !trajectoryIsMeasuredRate(thresholdName) {
			unmeasuredNames = append(unmeasuredNames, thresholdName)
		}
	}
	sort.Strings(unmeasuredNames)
	return unmeasuredNames
}

// trajectoryIsMeasuredRate reports whether Forge measures a rate with this name.
func trajectoryIsMeasuredRate(rateName string) bool {
	for _, measuredName := range trajectoryThresholdNames {
		if rateName == measuredName {
			return true
		}
	}
	return false
}

// trajectoryRateCounts is what one rate counted over the non-infra trajectories.
type trajectoryRateCounts struct {
	Passed       int  // items that passed
	Total        int  // items counted (passed, failed and unknown)
	UnknownItems int  // items counted as not passing that might have passed (outcome not checked)
	InfraItems   int  // weight of infra items, counted as passing in the best case
	InfraPresent bool // some infra item exists, even one with weight 0
}

// decideThresholdStatus turns one rate and its threshold into a status (R16).
// It fails only when the rate fails even in the best case, where every infra and unknown item passed.
func decideThresholdStatus(counts trajectoryRateCounts, threshold float64) sharedmodels.CheckStatus {
	if counts.Total == 0 {
		if counts.InfraPresent {
			return sharedmodels.CheckStatusErrorInfra
		}
		return sharedmodels.CheckStatusUnknown
	}

	bestCasePassed := counts.Passed + counts.UnknownItems + counts.InfraItems
	bestCaseTotal := counts.Total + counts.InfraItems
	if !trajectoryRateMeets(bestCasePassed, bestCaseTotal, threshold) {
		return sharedmodels.CheckStatusFail
	}
	if counts.InfraPresent {
		return sharedmodels.CheckStatusErrorInfra
	}
	if !trajectoryRateMeets(counts.Passed, counts.Total, threshold) {
		return sharedmodels.CheckStatusUnknown
	}
	return sharedmodels.CheckStatusPass
}

// trajectoryRateMeets reports whether passed/total reaches the threshold.
func trajectoryRateMeets(passed int, total int, threshold float64) bool {
	if total == 0 {
		return false
	}
	return float64(passed)/float64(total)+trajectoryThresholdTolerance >= threshold
}
