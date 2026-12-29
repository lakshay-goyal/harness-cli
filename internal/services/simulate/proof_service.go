package simulate

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/cron"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// Fixed wording and fixture values of the S06 proof runs.
const (
	DefaultProofTimeout    = 2 * time.Minute
	ProofSampleNewsTitle   = "Proof News: AI agents ship"
	ProofSampleNewsLink    = "https://example.com/news/1"
	proofFeedURL           = "https://example.com/feed.xml"
	proofScenarioIDPrefix  = "proof-"
	proofJSONSchemaVersion = 1

	proofScenarioFullRun          = "full_run"
	proofScenarioRepeatRun        = "repeat_run"
	proofScenarioEmptyInput       = "empty_input"
	proofScenarioSourceFails      = "source_fails"
	proofScenarioOutputRefused    = "output_refused"
	proofScenarioApprovalRejected = "approval_rejected"
	proofScenarioApprovalTimedOut = "approval_timed_out"
	proofScenarioHours24          = "hours_24"

	proofStatusNotDone   = "not_done"
	proofStatusSucceeded = "succeeded"
)

// ProofSend is one send attempt the product made in a proof run.
type ProofSend struct {
	NodeID    string         `json:"node_id,omitempty"`
	Connector string         `json:"connector,omitempty"`
	Operation string         `json:"operation,omitempty"`
	Payload   map[string]any `json:"payload,omitempty"`
	Refused   bool           `json:"refused,omitempty"`
}

// ProofRunOutcome is what one run of the product in a proof scenario did.
type ProofRunOutcome struct {
	RunID             string              `json:"run_id,omitempty"`
	Status            string              `json:"status"`
	NodesRun          int                 `json:"nodes_run"`
	NodesSkipped      int                 `json:"nodes_skipped"`
	FailedNode        string              `json:"failed_node,omitempty"`
	ErrorCode         string              `json:"error_code,omitempty"`
	Outputs           map[string]any      `json:"outputs,omitempty"`
	Sends             []ProofSend         `json:"sends,omitempty"`
	ConditionalRoutes map[string][]string `json:"conditional_routes,omitempty"`
}

// ProofOutcome is what one proof product run reports: what it tried to do (sends, failure logs, outputs) and
// whether the framework really ran.
type ProofOutcome struct {
	Status                string
	Framework             string
	FrameworkSteps        int
	Agents                []string            // agent roles that ran inside the framework (CrewAI)
	Tokens                int                 // tokens the framework reported as used (CrewAI)
	Branches              map[string][]string // conditional branch routes the compiled graph took (LangGraph)
	ConditionalRoutes     map[string][]string // every node's taken conditional route targets (LangGraph)
	GraphNodes            []string            // nodes the compiled graph registered (LangGraph)
	GraphEdges            [][]string          // conditional graph edges the compiled graph registered (LangGraph)
	ResumedAfterApproval  bool                // the graph paused for approval and continued later (LangGraph)
	RerunSteps            []string            // finished steps that ran again after approval (LangGraph)
	NodesRun              int
	NodesSkipped          int
	FailedNode            string
	ErrorCode             string
	Reason                string
	NotInstalled          bool
	Unsupported           bool // this product does not support this proof scenario; shown as not done on this row only
	Outputs               map[string]any
	Sends                 []ProofSend
	FailureLogs           int
	Runs                  []ProofRunOutcome
	ScheduleRuns          int
	AgentProofChecked     bool
	AgentToolsOnlyAllowed bool
	AgentStoppedAtLimit   bool
}

// ProofScenario is one fixed scenario of the S06 proof list. The same list is shared by every framework.
type ProofScenario struct {
	ID            string
	RowID         string
	Label         string
	Case          map[string]any
	ExpectedRuns  int
	ScheduleRuns  int
	SampleContent string
}

// ProductRunner runs the finished product once for one proof scenario and reports what it tried to do.
type ProductRunner interface {
	RunOnce(ctx context.Context, scenario ProofScenario) (ProofOutcome, error)
}

// ProofScenarios is the one scenario list shared by all frameworks: full run, repeat with the same input,
// empty input, source failure, refused output, approval rejected, approval timed out and 24 hours.
func ProofScenarios() []ProofScenario {
	return []ProofScenario{
		{ID: proofScenarioFullRun, RowID: verifymodels.ProofRowFullRun, Label: "Full run with sample news", SampleContent: ProofSampleNewsTitle},
		{ID: proofScenarioRepeatRun, RowID: verifymodels.ProofRowRepeatRun, Label: "Same news again", SampleContent: ProofSampleNewsTitle},
		{ID: proofScenarioEmptyInput, RowID: verifymodels.ProofRowEmptyInput, Label: "News input is empty", SampleContent: ProofSampleNewsTitle},
		{ID: proofScenarioSourceFails, RowID: verifymodels.ProofRowSourceFails, Label: "News site is down", SampleContent: ProofSampleNewsTitle},
		{ID: proofScenarioOutputRefused, RowID: verifymodels.ProofRowOutputRefused, Label: "Email is refused", SampleContent: ProofSampleNewsTitle},
		{ID: proofScenarioApprovalRejected, RowID: verifymodels.ProofRowApproval, Label: "You reject the email", SampleContent: ProofSampleNewsTitle},
		{ID: proofScenarioApprovalTimedOut, RowID: verifymodels.ProofRowApproval, Label: "The approval times out", SampleContent: ProofSampleNewsTitle},
		{ID: proofScenarioHours24, RowID: verifymodels.ProofRowHours24, Label: "24 hours", SampleContent: ProofSampleNewsTitle},
	}
}

// proofRowOrder is the fixed order of the rows on the proof sheet.
var proofRowOrder = []string{
	verifymodels.ProofRowFullRun, verifymodels.ProofRowRepeatRun, verifymodels.ProofRowEmptyInput,
	verifymodels.ProofRowSourceFails, verifymodels.ProofRowOutputRefused, verifymodels.ProofRowApproval,
	verifymodels.ProofRowHours24,
}

// proofRowLabels names each fixed row.
var proofRowLabels = map[string]string{
	verifymodels.ProofRowFullRun:       "Full run with sample news",
	verifymodels.ProofRowRepeatRun:     "Same news again",
	verifymodels.ProofRowEmptyInput:    "News input is empty",
	verifymodels.ProofRowSourceFails:   "News site is down",
	verifymodels.ProofRowOutputRefused: "Email is refused",
	verifymodels.ProofRowApproval:      "You reject the email",
	verifymodels.ProofRowHours24:       "24 hours",
}

type proofService struct {
	dependencies types.ProofDependencies
	settings     types.ProofSettings
	logger       *slog.Logger
	runnerFor    func(ctx context.Context, framework string, program shared.ProductProgram, specHash string) ProductRunner
}

// NewProofService is the factory for the S06 proof service.
func NewProofService(dependencies types.ProofDependencies, settings types.ProofSettings, logger *slog.Logger, currentTime func() time.Time) types.ProofService {
	service := &proofService{dependencies: dependencies, settings: settings, logger: logger}
	service.runnerFor = service.productRunnerFor
	return service
}

// NewProofServiceWithRunners builds a proof service with test product runners by framework.
func NewProofServiceWithRunners(dependencies types.ProofDependencies, settings types.ProofSettings, runners map[string]ProductRunner, logger *slog.Logger, currentTime func() time.Time) types.ProofService {
	service := &proofService{dependencies: dependencies, settings: settings, logger: logger}
	service.runnerFor = func(_ context.Context, framework string, _ shared.ProductProgram, _ string) ProductRunner {
		if runner, found := runners[framework]; found {
			return runner
		}
		return unavailableProofRunner{framework: framework}
	}
	return service
}

// RunProof loads the spec and intent, runs the shared scenarios through the product's runner and builds the sheet.
func (service *proofService) RunProof(ctx context.Context) (*verifymodels.ProofSheet, error) {
	spec, intent, framework, err := service.loadProofInputs()
	if err != nil {
		return nil, err
	}
	target := sharedmodelsTarget(framework)
	program, err := shared.ProductProgramFor(&target)
	if err != nil {
		return nil, err
	}
	specHash, err := service.proofSpecHash(spec, framework)
	if err != nil {
		return nil, err
	}
	productCheck, err := service.proofProductCheck(ctx, spec, framework, program)
	if err != nil {
		return nil, err
	}
	runner := &madeUpWebDataRunner{runner: service.runnerFor(ctx, framework, program, specHash), spec: spec, isN8n: framework == intakemodels.FrameworkN8n}
	sheet, err := RunProofScenariosWithSpec(ctx, spec, intent, framework, runner)
	if err != nil {
		return nil, err
	}
	runner.recordUntestedSteps(sheet)
	if productCheck != nil {
		sheet.ProductCheck = productCheck
	}
	service.logProofSummary(framework, sheet)
	return sheet, nil
}

// loadProofInputs reads the spec, intent and framework of the project's proof run.
func (service *proofService) loadProofInputs() (*designmodels.WorkflowSpec, *intakemodels.IntentContract, string, error) {
	spec, err := service.dependencies.SpecService.GetSpec(simulationSpecPathForDefault)
	if err != nil {
		return nil, nil, "", err
	}
	intent, err := service.dependencies.IntentService.GetIntent()
	if err != nil {
		return nil, nil, "", err
	}
	framework, err := intake.FrameworkOf(intent)
	if err != nil {
		return nil, nil, "", err
	}
	return spec, intent, framework, nil
}

// proofSpecHash returns the spec hash only for n8n, the framework whose proof runner checks product files.
func (service *proofService) proofSpecHash(spec *designmodels.WorkflowSpec, framework string) (string, error) {
	if framework != intakemodels.FrameworkN8n {
		return "", nil
	}
	return service.dependencies.SpecService.SpecHash(spec)
}

// proofProductCheck runs the product check summary when the spec uses blocks and is not n8n.
func (service *proofService) proofProductCheck(ctx context.Context, spec *designmodels.WorkflowSpec, framework string,
	program shared.ProductProgram) (*verifymodels.ProductCheckSummary, error) {
	if !specUsesBlocks(spec) || framework == intakemodels.FrameworkN8n {
		return nil, nil
	}
	return service.productCheckSummary(ctx, spec, framework, program)
}

// logProofSummary writes the proof sheet counts when a logger is configured.
func (service *proofService) logProofSummary(framework string, sheet *verifymodels.ProofSheet) {
	if service.logger == nil {
		return
	}
	passed, failed, notDone := sheet.Counts()
	service.logger.Info("proof sheet finished", "framework", framework, "passed", passed, "failed", failed, "not_done", notDone)
}

// productCheckSummary runs the S02 product check levels 1 and 2 and returns them for the proof sheet. Level 3 is
// the proof sheet itself, so CheckProduct stops after level 2 here.
func (service *proofService) productCheckSummary(ctx context.Context, spec *designmodels.WorkflowSpec, framework string, program shared.ProductProgram) (*verifymodels.ProductCheckSummary, error) {
	specHash, err := service.dependencies.SpecService.SpecHash(spec)
	if err != nil {
		return nil, err
	}
	store := service.dependencies.ProjectFileStore
	if store == nil {
		store = storage.NewLocalFileStore(service.settings.ProjectDirectory)
	}
	folder := program.Directory
	if folder == "" {
		folder = "."
	}
	report, err := CheckProduct(ctx, ProductCheckRequest{
		Framework: framework, Store: store, Folder: folder, Spec: spec, SpecHash: specHash,
		NodeRunner: service.dependencies.NodeRunner, ProjectDirectory: service.settings.ProjectDirectory,
		PythonProgram: service.pythonProgramFor(ctx, framework), Timeout: service.settings.Timeout, SkipProof: true,
	})
	if err != nil {
		return nil, err
	}
	return report.Summary(), nil
}

// sharedmodelsTarget returns the small target shape ProductProgramFor expects.
func sharedmodelsTarget(framework string) sharedmodels.ProductTarget {
	return sharedmodels.ProductTarget{Framework: framework}
}

// RunProofScenariosWithSpec runs every shared proof scenario against a runner and judges the outcomes into a sheet.
func RunProofScenariosWithSpec(ctx context.Context, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, framework string, runner ProductRunner) (*verifymodels.ProofSheet, error) {
	return RunProofScenarios(ctx, spec, intent, framework, runner, ProofScenarios())
}

// proofRowResult is the judged result of one scenario for one sheet row.
type proofRowResult struct {
	passed  bool
	notDone bool
	detail  string
}

// RunProofScenarios is the judge of one proof sheet: it fills each scenario case from the spec, runs the runner
// and builds the rows. A not-installed framework or a runner that cannot start makes every row "not done"; a
// wrongly labelled framework or a framework whose steps did not use it fails the row.
func RunProofScenarios(ctx context.Context, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, framework string, runner ProductRunner, scenarios []ProofScenario) (*verifymodels.ProofSheet, error) {
	sheet := newProofSheet(framework)
	byRow := map[string][]proofRowResult{}
	notDoneReason := ""
	agentProofChecked := false
	agentProofPassed := true
	for _, base := range scenarios {
		scenario, err := prepareProofScenario(spec, base)
		if err != nil {
			return nil, err
		}
		if framework == intakemodels.FrameworkN8n && scenario.ID == "hours_24" {
			scenario.ExpectedRuns = 2
		}
		if notDoneReason != "" {
			addProofRowResult(byRow, scenario.RowID, proofRowResult{detail: notDoneReason})
			continue
		}
		reason, err := runOneProofScenario(ctx, sheet, intent, framework, runner, spec, scenario, byRow, &agentProofChecked, &agentProofPassed)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			notDoneReason = reason
		}
	}
	sheet.Rows = buildProofRows(byRow, notDoneReason)
	if framework == intakemodels.FrameworkAgentSDK {
		sheet.Rows = insertAgentSDKProofRow(sheet.Rows, agentProofChecked, agentProofPassed, notDoneReason)
	}
	return sheet, nil
}

// newProofSheet starts an empty sheet for one product.
func newProofSheet(framework string) *verifymodels.ProofSheet {
	notes := []string{verifymodels.ProofSpeedNote}
	if hourNote := verifymodels.Proof24HourNote(framework); hourNote != "" {
		notes = append(notes, hourNote)
	}
	return &verifymodels.ProofSheet{
		SchemaVersion: verifymodels.CurrentProofSheetVersion,
		Product:       verifymodels.ProofProductName(framework) + " project",
		Framework:     framework,
		Rows:          []verifymodels.ProofRow{},
		Notes:         notes,
	}
}

// prepareProofScenario fills the spec-specific case and expected run count of one shared scenario.
func prepareProofScenario(spec *designmodels.WorkflowSpec, base ProofScenario) (ProofScenario, error) {
	scenario := base
	if scenario.SampleContent == "" {
		scenario.SampleContent = ProofSampleNewsTitle
	}
	scenarioCase, err := proofScenarioCase(spec, scenario)
	if err != nil {
		return ProofScenario{}, err
	}
	scenario.Case = scenarioCase
	if scenario.ID == proofScenarioHours24 {
		scenario.ExpectedRuns = countProof24HourRuns(spec)
		scenario.ScheduleRuns = scenario.ExpectedRuns
	}
	return scenario, nil
}

// runOneProofScenario runs and judges one scenario, recording its result. It returns a not-done reason when the
// framework is missing or the runner could not start.
func runOneProofScenario(ctx context.Context, sheet *verifymodels.ProofSheet, intent *intakemodels.IntentContract, framework string, runner ProductRunner, spec *designmodels.WorkflowSpec, scenario ProofScenario, byRow map[string][]proofRowResult, agentProofChecked *bool, agentProofPassed *bool) (string, error) {
	outcome, err := runner.RunOnce(ctx, scenario)
	if err != nil {
		return proofRunError(ctx, err)
	}
	if outcome.Unsupported {
		addProofRowResult(byRow, scenario.RowID, proofRowResult{notDone: true, detail: proofNotDoneText(outcome.Reason)})
		return "", nil
	}
	recordProofOutcomeProgress(sheet, outcome, agentProofChecked, agentProofPassed)
	if reason, notDone := proofOutcomeNotDone(outcome, framework); notDone {
		addProofRowResult(byRow, scenario.RowID, proofRowResult{detail: reason})
		return reason, nil
	}
	// The full run proves the framework ran a step. Other scenarios may rightly run no AI step (empty input,
	// failed source), so their row still checks the printed framework but not a step count.
	runProof := intake.FrameworkRunProof{
		PrintedFramework: outcome.Framework,
		FrameworkSteps:   outcome.FrameworkSteps,
		AllowZeroSteps:   scenario.ID != proofScenarioFullRun,
	}
	if err := intake.CheckFrameworkRunProof(intent, runProof); err != nil {
		addProofRowResult(byRow, scenario.RowID, proofRowResult{detail: err.Error()})
		return "", nil //nolint:nilerr // the framework-run-proof error is recorded as the row detail
	}
	if detail, failed := frameworkProofFailure(spec, framework, scenario, outcome); failed {
		addProofRowResult(byRow, scenario.RowID, proofRowResult{detail: detail})
		return "", nil
	}
	passed, detail := judgeProofScenario(framework, spec, scenario, outcome)
	addProofRowResult(byRow, scenario.RowID, proofRowResult{passed: passed, detail: detail})
	return "", nil
}

// proofRunError turns a runner error into a cancellation error or a not-done reason.
func proofRunError(ctx context.Context, err error) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return proofNotDoneText(err.Error()), nil
}

// recordProofOutcomeProgress records the agent proof flags and the highest framework step count.
func recordProofOutcomeProgress(sheet *verifymodels.ProofSheet, outcome ProofOutcome, agentProofChecked *bool, agentProofPassed *bool) {
	if outcome.AgentProofChecked {
		*agentProofChecked = true
		if !outcome.AgentToolsOnlyAllowed || !outcome.AgentStoppedAtLimit {
			*agentProofPassed = false
		}
	}
	if outcome.FrameworkSteps > sheet.FrameworkSteps {
		sheet.FrameworkSteps = outcome.FrameworkSteps
	}
}

// proofOutcomeNotDone reports whether an outcome is not installed or not done, and its formatted reason.
func proofOutcomeNotDone(outcome ProofOutcome, framework string) (string, bool) {
	if !outcome.NotInstalled && outcome.Status != proofStatusNotDone &&
		!strings.HasPrefix(strings.ToLower(outcome.Reason), verifymodels.ProofNotDonePrefix) {
		return "", false
	}
	reason := outcome.Reason
	if reason == "" {
		reason = verifymodels.NotInstalledDetail(framework)
	}
	return proofNotDoneText(reason), true
}

// frameworkProofFailure runs the extra CrewAI or LangGraph full-run proof checks.
func frameworkProofFailure(spec *designmodels.WorkflowSpec, framework string, scenario ProofScenario, outcome ProofOutcome) (string, bool) {
	switch framework {
	case intakemodels.FrameworkCrewAI:
		passed, detail := judgeCrewAIProof(spec, scenario, outcome)
		return detail, !passed
	case intakemodels.FrameworkLangGraph:
		passed, detail := judgeLangGraphProof(spec, scenario, outcome)
		return detail, !passed
	}
	return "", false
}

// judgeCrewAIProof checks the extra CrewAI full-run row: the expected agents ran and the framework reported used
// tokens above 0. A spec with no AI step has nothing to prove here; its full-run step count is checked above.
func judgeCrewAIProof(spec *designmodels.WorkflowSpec, scenario ProofScenario, outcome ProofOutcome) (bool, string) {
	if scenario.ID != "full_run" {
		return true, ""
	}
	expectedRoles := expectedCrewAIRoles(spec, proofRunsOf(outcome))
	if len(expectedRoles) == 0 {
		return true, ""
	}
	// Each AI step has one agent, so a role used by two steps needs two runs; counting keeps that check.
	ranCounts := map[string]int{}
	for _, role := range outcome.Agents {
		ranCounts[role]++
	}
	missing := []string{}
	for _, role := range expectedRoles {
		if ranCounts[role] > 0 {
			ranCounts[role]--
			continue
		}
		missing = append(missing, role)
	}
	if len(missing) > 0 {
		return false, "expected agents did not run: " + strings.Join(missing, ", ")
	}
	if outcome.Tokens <= 0 {
		return false, "the framework reported no used tokens"
	}
	return true, ""
}

// expectedCrewAIRoles lists the AI step roles that should run. On a branched spec the full run skips untaken
// branches, so only AI nodes with a captured output ran and are expected.
func expectedCrewAIRoles(spec *designmodels.WorkflowSpec, runs []ProofRunOutcome) []string {
	if spec == nil {
		return nil
	}
	roles := []string{}
	branchedRun := proofSpecHasBranch(spec) && len(runs) > 0 && len(runs[0].Outputs) > 0
	for _, node := range spec.Nodes {
		if !definitions.IsCrewAIStep(node) {
			continue
		}
		if branchedRun {
			if _, ran := runs[0].Outputs[node.ID]; !ran {
				continue
			}
		}
		roles = append(roles, definitions.CrewAIAgentRole(node))
	}
	return roles
}

// judgeLangGraphProof checks the extra LangGraph full-run proof: the compiled graph matches the design edges, a
// branch was taken, and an approval paused the graph and continued later without running finished steps again.
func judgeLangGraphProof(spec *designmodels.WorkflowSpec, scenario ProofScenario, outcome ProofOutcome) (bool, string) {
	if scenario.ID != "full_run" {
		return true, ""
	}
	if len(outcome.GraphNodes) == 0 || len(outcome.GraphEdges) == 0 {
		return false, "the run reported no graph evidence"
	}
	if detail := langGraphGraphMismatch(spec, outcome); detail != "" {
		return false, detail
	}
	if len(outcome.RerunSteps) > 0 {
		return false, "steps ran again after approval: " + strings.Join(outcome.RerunSteps, ", ")
	}
	if detail := langGraphBranchMismatch(spec, outcome); detail != "" {
		return false, detail
	}
	if detail := langGraphRouteMismatch(spec, outcome); detail != "" {
		return false, detail
	}
	if langGraphApprovalVisited(spec, outcome) && !outcome.ResumedAfterApproval {
		return false, "the run did not continue after approval"
	}
	return true, ""
}

// langGraphGraphMismatch compares the graph the product reported with the design's nodes and edges.
func langGraphGraphMismatch(spec *designmodels.WorkflowSpec, outcome ProofOutcome) string {
	if len(outcome.GraphNodes) != len(spec.Nodes) {
		return fmt.Sprintf("the graph has %d nodes, the design has %d", len(outcome.GraphNodes), len(spec.Nodes))
	}
	reportedNodes := map[string]bool{}
	for _, nodeID := range outcome.GraphNodes {
		reportedNodes[nodeID] = true
	}
	for _, node := range spec.Nodes {
		if !reportedNodes[node.ID] {
			return "the graph is missing step " + node.ID
		}
	}
	reportedEdges := map[string]bool{}
	for _, edge := range outcome.GraphEdges {
		if len(edge) == 2 {
			reportedEdges[edge[0]+"->"+edge[1]] = true
		}
	}
	designEdges := map[string]bool{}
	for _, edge := range spec.Edges {
		designEdges[edge[0]+"->"+edge[1]] = true
		if !reportedEdges[edge[0]+"->"+edge[1]] {
			return fmt.Sprintf("the graph is missing edge %s -> %s", edge[0], edge[1])
		}
	}
	if len(reportedEdges) != len(designEdges) {
		return "the graph has edges the design does not name"
	}
	return ""
}

// langGraphBranchMismatch checks that a design with a branch took one, and every taken step is a direct successor.
func langGraphBranchMismatch(spec *designmodels.WorkflowSpec, outcome ProofOutcome) string {
	hasBranch, branchNodes := langGraphBranchNodes(spec)
	if hasBranch && len(outcome.Branches) == 0 {
		return "the graph took no branch"
	}
	for branchID, taken := range outcome.Branches {
		if !branchNodes[branchID] {
			return "the graph reported a branch at " + branchID + ", which is not a branch step"
		}
		if len(taken) == 0 {
			return "branch " + branchID + " took no step"
		}
		for _, target := range taken {
			if !directGraphSuccessor(spec.Edges, branchID, target) {
				return fmt.Sprintf("branch %s took %s, which is not a direct successor", branchID, target)
			}
		}
	}
	return ""
}

// langGraphBranchNodes reports whether the spec has branches and which nodes are branch steps.
func langGraphBranchNodes(spec *designmodels.WorkflowSpec) (bool, map[string]bool) {
	hasBranch := false
	branchNodes := map[string]bool{}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindBranch || node.Block == "flow.condition" {
			hasBranch = true
			branchNodes[node.ID] = true
		}
	}
	return hasBranch, branchNodes
}

// directGraphSuccessor reports whether a direct edge goes from one node to another.
func directGraphSuccessor(edges [][2]string, from string, to string) bool {
	for _, edge := range edges {
		if edge[0] == from && edge[1] == to {
			return true
		}
	}
	return false
}

// langGraphRouteMismatch checks every taken conditional route target, branch route consistency and failed-check
// failure-route targets against the design.
func langGraphRouteMismatch(spec *designmodels.WorkflowSpec, outcome ProofOutcome) string {
	if len(outcome.ConditionalRoutes) == 0 {
		return "the run reported no conditional route evidence"
	}
	nodes, successors := langGraphGraphIndex(spec)
	if problem := langGraphRouteTargetsProblem(nodes, successors, outcome); problem != "" {
		return problem
	}
	if problem := langGraphBranchRouteProblem(outcome); problem != "" {
		return problem
	}
	return langGraphCheckRouteProblem(nodes, outcome)
}

// langGraphGraphIndex maps the spec's nodes and each node's direct successors.
func langGraphGraphIndex(spec *designmodels.WorkflowSpec) (map[string]designmodels.SpecNode, map[string]map[string]bool) {
	nodes := map[string]designmodels.SpecNode{}
	successors := map[string]map[string]bool{}
	for _, node := range spec.Nodes {
		nodes[node.ID] = node
	}
	for _, edge := range spec.Edges {
		if successors[edge[0]] == nil {
			successors[edge[0]] = map[string]bool{}
		}
		successors[edge[0]][edge[1]] = true
	}
	return nodes, successors
}

// langGraphRouteTargetsProblem checks each conditional route names a design step and a direct successor.
func langGraphRouteTargetsProblem(nodes map[string]designmodels.SpecNode, successors map[string]map[string]bool, outcome ProofOutcome) string {
	for nodeID, targets := range outcome.ConditionalRoutes {
		if _, found := nodes[nodeID]; !found {
			return "conditional route names " + nodeID + ", which is not a design step"
		}
		for _, target := range targets {
			if !successors[nodeID][target] {
				return fmt.Sprintf("conditional route at %s took %s, which is not a direct successor", nodeID, target)
			}
		}
	}
	return ""
}

// langGraphBranchRouteProblem checks each taken branch matches its conditional route.
func langGraphBranchRouteProblem(outcome ProofOutcome) string {
	for branchID, taken := range outcome.Branches {
		if routes, found := outcome.ConditionalRoutes[branchID]; !found || !slices.Equal(routes, taken) {
			return "conditional route at branch " + branchID + " does not match the branch taken"
		}
	}
	return ""
}

// langGraphCheckRouteProblem checks a failed check routed to its on_fail target.
func langGraphCheckRouteProblem(nodes map[string]designmodels.SpecNode, outcome ProofOutcome) string {
	outputs := proofLastOutputs(outcome)
	for nodeID, node := range nodes {
		if node.Kind != designmodels.NodeKindCheck {
			continue
		}
		failureTarget := routeTargetOf(node.OnFail)
		if failureTarget == "" {
			continue
		}
		output, found := outputs[nodeID].(map[string]any)
		if !found {
			continue
		}
		passed, hasPassed := output["passed"].(bool)
		if !hasPassed || passed {
			continue
		}
		if routes, found := outcome.ConditionalRoutes[nodeID]; !found || !slices.Equal(routes, []string{failureTarget}) {
			return "failed check " + nodeID + " did not route to " + failureTarget
		}
	}
	return ""
}

// proofLastOutputs returns the captured outputs of the last proof run.
func proofLastOutputs(outcome ProofOutcome) map[string]any {
	if len(outcome.Outputs) > 0 {
		return outcome.Outputs
	}
	runs := proofRunsOf(outcome)
	for index := len(runs) - 1; index >= 0; index-- {
		if len(runs[index].Outputs) > 0 {
			return runs[index].Outputs
		}
	}
	return nil
}

// langGraphApprovalVisited reports whether the run reached an approval step along the branches it took.
func langGraphApprovalVisited(spec *designmodels.WorkflowSpec, outcome ProofOutcome) bool {
	approvals, branches, nodes := langGraphNodeRoles(spec)
	if len(approvals) == 0 {
		return false
	}
	successors, incoming := langGraphSuccessors(spec.Edges)
	waiting := langGraphStartNodes(spec, incoming)
	visited := map[string]bool{}
	for len(waiting) > 0 {
		nodeID := waiting[0]
		waiting = waiting[1:]
		if visited[nodeID] {
			continue
		}
		visited[nodeID] = true
		if approvals[nodeID] {
			return true
		}
		if branches[nodeID] {
			waiting = append(waiting, outcome.Branches[nodeID]...)
			continue
		}
		failureTarget := routeTargetOf(nodes[nodeID].OnFail)
		for _, target := range successors[nodeID] {
			if target != failureTarget {
				waiting = append(waiting, target)
			}
		}
	}
	return false
}

// langGraphNodeRoles classifies a spec's nodes as approval, branch and all nodes.
func langGraphNodeRoles(spec *designmodels.WorkflowSpec) (map[string]bool, map[string]bool, map[string]designmodels.SpecNode) {
	approvals := map[string]bool{}
	branches := map[string]bool{}
	nodes := map[string]designmodels.SpecNode{}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindHuman || node.Block == "approval.ask" {
			approvals[node.ID] = true
		}
		if node.Kind == designmodels.NodeKindBranch || node.Block == "flow.condition" {
			branches[node.ID] = true
		}
		nodes[node.ID] = node
	}
	return approvals, branches, nodes
}

// langGraphSuccessors lists the successor nodes of each node and which nodes have an incoming edge.
func langGraphSuccessors(edges [][2]string) (map[string][]string, map[string]bool) {
	successors := map[string][]string{}
	incoming := map[string]bool{}
	for _, edge := range edges {
		successors[edge[0]] = append(successors[edge[0]], edge[1])
		incoming[edge[1]] = true
	}
	return successors, incoming
}

// langGraphStartNodes lists the spec's root nodes, or its first node when every node has an incoming edge.
func langGraphStartNodes(spec *designmodels.WorkflowSpec, incoming map[string]bool) []string {
	waiting := []string{}
	for _, node := range spec.Nodes {
		if !incoming[node.ID] {
			waiting = append(waiting, node.ID)
		}
	}
	if len(waiting) == 0 && len(spec.Nodes) > 0 {
		waiting = append(waiting, spec.Nodes[0].ID)
	}
	return waiting
}

// routeTargetOf returns the node named by on_fail "route(<id>)", or "" when there is none.
func routeTargetOf(onFail string) string {
	if !strings.HasPrefix(onFail, "route(") || !strings.HasSuffix(onFail, ")") {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(onFail, "route("), ")")
}

// proofNotDoneText makes sure a not-done detail starts with the fixed wording, once.
func proofNotDoneText(detail string) string {
	trimmed := strings.TrimSpace(detail)
	if trimmed == "" {
		return verifymodels.ProofNotDonePrefix
	}
	if strings.HasPrefix(strings.ToLower(trimmed), verifymodels.ProofNotDonePrefix) {
		return trimmed
	}
	return verifymodels.ProofNotDonePrefix + ": " + trimmed
}

// addProofRowResult remembers one scenario's result for its row.
func addProofRowResult(byRow map[string][]proofRowResult, rowID string, result proofRowResult) {
	byRow[rowID] = append(byRow[rowID], result)
}

// buildProofRows turns the recorded results into the fixed sheet rows and appends the real-email not-done row.
func buildProofRows(byRow map[string][]proofRowResult, notDoneReason string) []verifymodels.ProofRow {
	rows := []verifymodels.ProofRow{}
	for _, rowID := range proofRowOrder {
		row := verifymodels.ProofRow{ID: rowID, Label: proofRowLabels[rowID]}
		if notDoneReason != "" {
			row.Status = verifymodels.ProofStatusNotDone
			row.Detail = notDoneReason
			rows = append(rows, row)
			continue
		}
		results := byRow[rowID]
		if len(results) == 0 {
			row.Status = verifymodels.ProofStatusNotDone
			row.Detail = verifymodels.ProofNotDonePrefix + ": not run"
			rows = append(rows, row)
			continue
		}
		setProofRowFromResults(&row, results)
		rows = append(rows, row)
	}
	return append(rows, verifymodels.ProofRow{
		ID: verifymodels.ProofRowRealEmail, Label: verifymodels.ProofRealEmailLabel,
		Status: verifymodels.ProofStatusNotDone, Detail: verifymodels.ProofRealEmailDetail,
	})
}

// insertAgentSDKProofRow adds the Agent SDK extra row: the agent used only its allowed tools and stopped at its
// limit. It is inserted before the real-email row.
func insertAgentSDKProofRow(rows []verifymodels.ProofRow, checked bool, passed bool, notDoneReason string) []verifymodels.ProofRow {
	row := verifymodels.ProofRow{ID: verifymodels.ProofRowAgentSDKTools, Label: verifymodels.ProofAgentSDKToolsLabel}
	switch {
	case notDoneReason != "":
		row.Status = verifymodels.ProofStatusNotDone
		row.Detail = notDoneReason
	case !checked:
		row.Status = verifymodels.ProofStatusNotDone
		row.Detail = verifymodels.ProofNotDonePrefix + ": not run"
	case passed:
		row.Status = verifymodels.ProofStatusPassed
		row.Detail = "used only allowed tools and stopped at step_cap"
	default:
		row.Status = verifymodels.ProofStatusFailed
		row.Detail = "an agent used a tool outside its allowlist or did not stop at its limit"
	}
	inserted := []verifymodels.ProofRow{}
	for _, existing := range rows {
		if existing.ID == verifymodels.ProofRowRealEmail {
			inserted = append(inserted, row)
		}
		inserted = append(inserted, existing)
	}
	if len(inserted) == len(rows) {
		inserted = append(inserted, row)
	}
	return inserted
}

// setProofRowFromResults marks a row failed if any of its scenarios failed, else passed with the first detail.
func setProofRowFromResults(row *verifymodels.ProofRow, results []proofRowResult) {
	row.Status = verifymodels.ProofStatusPassed
	for _, result := range results {
		if result.notDone {
			row.Status = verifymodels.ProofStatusNotDone
			row.Detail = result.detail
			return
		}
		if !result.passed {
			row.Status = verifymodels.ProofStatusFailed
			row.Detail = result.detail
			return
		}
	}
	row.Detail = results[0].detail
}

// judgeProofScenario judges one scenario outcome against its pass rule.
func judgeProofScenario(framework string, spec *designmodels.WorkflowSpec, scenario ProofScenario, outcome ProofOutcome) (bool, string) {
	if outcome.ErrorCode == n8nImportFailedCode {
		detail := "the n8n workflow failed its import check"
		if outcome.Reason != "" {
			detail = outcome.Reason
		}
		return false, detail
	}
	runs := proofRunsOf(outcome)
	switch scenario.ID {
	case proofScenarioFullRun:
		return judgeProofFullRun(spec, scenario, runs)
	case proofScenarioRepeatRun:
		return judgeProofRepeat(runs)
	case proofScenarioEmptyInput:
		return judgeProofEmpty(runs)
	case proofScenarioSourceFails:
		return judgeProofSourceFails(runs, outcome.FailureLogs, specHasFailureLog(spec))
	case proofScenarioOutputRefused:
		return judgeProofOutputRefusedForSpec(spec, runs, outcome.FailureLogs)
	case proofScenarioApprovalRejected, proofScenarioApprovalTimedOut:
		return judgeProofApprovalForSpec(spec, runs)
	case proofScenarioHours24:
		return judgeProof24Hours(framework, scenario, runs, outcome.ScheduleRuns)
	}
	return false, "unknown proof scenario " + scenario.ID
}

// proofSpecHasBranch reports whether a step of the spec can branch, so a skipped alternative is expected.
func proofSpecHasBranch(spec *designmodels.WorkflowSpec) bool {
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindBranch {
			return true
		}
	}
	return false
}

func proofRunsOf(outcome ProofOutcome) []ProofRunOutcome {
	if len(outcome.Runs) > 0 {
		return outcome.Runs
	}
	return []ProofRunOutcome{{
		Status: outcome.Status, NodesRun: outcome.NodesRun, NodesSkipped: outcome.NodesSkipped,
		FailedNode: outcome.FailedNode, ErrorCode: outcome.ErrorCode, Outputs: outcome.Outputs, Sends: outcome.Sends,
	}}
}

func judgeProofFullRun(spec *designmodels.WorkflowSpec, scenario ProofScenario, runs []ProofRunOutcome) (bool, string) {
	run := runs[0]
	if run.Status != proofStatusSucceeded {
		return false, proofRunFailureDetail(run)
	}
	if detail := proofNodeCountDetail(spec, run); detail != "" {
		return false, detail
	}
	if len(run.Outputs) == 0 {
		return false, "no output was captured"
	}
	if scenario.SampleContent != "" && !proofOutcomeContains(run, scenario.SampleContent) {
		return false, "the output did not come from the sample input"
	}
	return true, "every step ran, one output captured from the sample news"
}

// proofRunFailureDetail names the failed step and code when the run recorded them.
func proofRunFailureDetail(run ProofRunOutcome) string {
	if run.FailedNode != "" || run.ErrorCode != "" {
		return fmt.Sprintf("step %s: %s", run.FailedNode, run.ErrorCode)
	}
	return "the run did not succeed"
}

// proofNodeCountDetail checks the number of steps that ran, allowing a skipped branch only when the spec has one.
// A trigger node is the event that starts a run, not an executable step every product runs: the shared Node engine
// runs it as a step while the simple single-agent project counts it as skipped, so a trigger may be counted either
// way. Every non-trigger step must run unless the spec has a branch.
func proofNodeCountDetail(spec *designmodels.WorkflowSpec, run ProofRunOutcome) string {
	if proofSpecHasBranch(spec) {
		if run.NodesRun < 1 || run.NodesRun+run.NodesSkipped != len(spec.Nodes) {
			return fmt.Sprintf("%d of %d steps ran", run.NodesRun, len(spec.Nodes))
		}
		return ""
	}
	executableSteps, triggerSteps := proofExecutableAndTriggerCounts(spec)
	if run.NodesRun < executableSteps || run.NodesSkipped > triggerSteps || run.NodesRun+run.NodesSkipped != len(spec.Nodes) {
		return fmt.Sprintf("%d of %d steps ran", run.NodesRun, len(spec.Nodes))
	}
	return ""
}

// proofExecutableAndTriggerCounts counts the non-trigger steps that must run and the trigger nodes that may run or
// be skipped.
func proofExecutableAndTriggerCounts(spec *designmodels.WorkflowSpec) (int, int) {
	triggerSteps := 0
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindTrigger {
			triggerSteps++
		}
	}
	return len(spec.Nodes) - triggerSteps, triggerSteps
}

func judgeProofRepeat(runs []ProofRunOutcome) (bool, string) {
	if len(runs) < 2 {
		return false, "the workflow ran only once"
	}
	first, second := runs[0], runs[1]
	if first.Status != proofStatusSucceeded || second.Status != proofStatusSucceeded {
		return false, "a run did not succeed"
	}
	if len(successfulProofSends(second.Sends)) > 0 {
		return false, "the second run sent again"
	}
	seen := map[string]bool{}
	for _, run := range runs {
		for _, send := range successfulProofSends(run.Sends) {
			key := proofSendKey(send)
			if seen[key] {
				return false, "a send was repeated"
			}
			seen[key] = true
		}
	}
	return true, "nothing sent twice"
}

func judgeProofEmpty(runs []ProofRunOutcome) (bool, string) {
	if len(runs) == 0 || !anyRunSucceeded(runs) {
		return false, "the run did not succeed"
	}
	for _, run := range runs {
		for _, send := range run.Sends {
			if !proofSendIsNothingNew(send) {
				return false, "something was sent for empty input"
			}
		}
	}
	return true, "nothing sent"
}

func judgeProofSourceFails(runs []ProofRunOutcome, failureLogs int, hasFailureLog bool) (bool, string) {
	for _, run := range runs {
		if run.Status == proofStatusSucceeded {
			return false, "the run succeeded although the source failed"
		}
		if len(run.Sends) > 0 {
			return false, "something was sent although the source failed"
		}
	}
	// A workflow without a failure-log step stops on the failed source, writes and sends nothing, and the failed run
	// is how the person is told (failure_policy): that is the right handling.
	if !hasFailureLog && failureLogs == 0 {
		return true, "the run stopped on the failed source; nothing was written or sent"
	}
	if failureLogs != 1 {
		return false, fmt.Sprintf("the failure was logged %d times", failureLogs)
	}
	return true, "failure logged once, nothing sent"
}

// judgeProofOutputRefusedForSpec passes a workflow that sends nothing (no send can be refused), else judges the run.
func judgeProofOutputRefusedForSpec(spec *designmodels.WorkflowSpec, runs []ProofRunOutcome, failureLogs int) (bool, string) {
	if !specSendsSomething(spec) {
		return true, "the workflow sends nothing, so no send can be refused"
	}
	return judgeProofOutputRefused(runs, failureLogs)
}

// judgeProofApprovalForSpec passes a workflow that sends nothing and has no approval step, else judges the run.
func judgeProofApprovalForSpec(spec *designmodels.WorkflowSpec, runs []ProofRunOutcome) (bool, string) {
	if !specSendsSomething(spec) && !specHasApproval(spec) {
		return true, "the workflow sends nothing and has no approval step, so nothing waits for approval"
	}
	return judgeProofApproval(runs)
}

// specSendsSomething reports whether the workflow sends to the outside world (an external_write step or email.send).
func specSendsSomething(spec *designmodels.WorkflowSpec) bool {
	if spec == nil {
		return true
	}
	for _, node := range spec.Nodes {
		if node.Effects == designmodels.NodeEffectExternalWrite || node.Block == "email.send" {
			return true
		}
	}
	return false
}

// specHasApproval reports whether the workflow has an approval step (a human node or approval.ask).
func specHasApproval(spec *designmodels.WorkflowSpec) bool {
	if spec == nil {
		return true
	}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindHuman || node.Block == "approval.ask" {
			return true
		}
	}
	return false
}

// specHasFailureLog reports whether the workflow has a failure-log step (block log.write).
func specHasFailureLog(spec *designmodels.WorkflowSpec) bool {
	if spec == nil {
		return false
	}
	for _, node := range spec.Nodes {
		if node.Block == "log.write" {
			return true
		}
	}
	return false
}

func judgeProofOutputRefused(runs []ProofRunOutcome, failureLogs int) (bool, string) {
	refused, sent := 0, 0
	for _, run := range runs {
		for _, send := range run.Sends {
			if send.Refused {
				refused++
			} else {
				sent++
			}
		}
	}
	if refused != 1 {
		return false, fmt.Sprintf("the send was refused %d times", refused)
	}
	if sent != 0 {
		return false, "a refused send was sent a second time"
	}
	if failureLogs != 1 {
		return false, fmt.Sprintf("the failure was logged %d times", failureLogs)
	}
	return true, "failure logged once, no second send"
}

func judgeProofApproval(runs []ProofRunOutcome) (bool, string) {
	for _, run := range runs {
		if len(run.Sends) > 0 {
			return false, "something was sent without approval"
		}
		if run.Status == proofStatusSucceeded {
			return false, "the run succeeded without approval"
		}
	}
	return true, "nothing sent"
}

func judgeProof24Hours(framework string, scenario ProofScenario, runs []ProofRunOutcome, scheduleRuns int) (bool, string) {
	expected := scenario.ExpectedRuns
	if expected <= 0 {
		expected = len(runs)
	}
	if len(runs) != expected {
		return false, fmt.Sprintf("%d of %d runs", len(runs), expected)
	}
	for _, run := range runs {
		if run.Status != proofStatusSucceeded {
			return false, fmt.Sprintf("%d of %d runs worked", countSucceededRuns(runs), expected)
		}
	}
	if framework == frameworkN8nName {
		if scenario.ScheduleRuns <= 0 {
			return false, "the 24-hour case has no planned schedule fires"
		}
		if scheduleRuns != scenario.ScheduleRuns {
			return false, fmt.Sprintf("the schedule fired %d times, expected %d", scheduleRuns, scenario.ScheduleRuns)
		}
		if expected == 2 {
			return true, fmt.Sprintf("schedule checked with internal/cron (%d fires); workflow ran twice (2 of 2)", scenario.ScheduleRuns)
		}
	}
	return true, fmt.Sprintf("%d of %d", len(runs), expected)
}

func successfulProofSends(sends []ProofSend) []ProofSend {
	result := []ProofSend{}
	for _, send := range sends {
		if !send.Refused {
			result = append(result, send)
		}
	}
	return result
}

func proofSendKey(send ProofSend) string {
	return send.Connector + "." + send.Operation + ":" + proofJSONText(send.Payload)
}

func proofSendIsNothingNew(send ProofSend) bool {
	text := strings.ToLower(proofJSONText(send.Payload))
	return strings.Contains(text, "nothing new")
}

func proofOutcomeContains(run ProofRunOutcome, wanted string) bool {
	if strings.Contains(proofJSONText(run.Outputs), wanted) {
		return true
	}
	return strings.Contains(proofJSONText(run.Sends), wanted)
}

// proofJSONText encodes a proof value as JSON text, or "" when it cannot be encoded.
func proofJSONText(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func anyRunSucceeded(runs []ProofRunOutcome) bool {
	for _, run := range runs {
		if run.Status == proofStatusSucceeded {
			return true
		}
	}
	return false
}

func countSucceededRuns(runs []ProofRunOutcome) int {
	count := 0
	for _, run := range runs {
		if run.Status == proofStatusSucceeded {
			count++
		}
	}
	return count
}

// proofScenarioCase builds the shared case JSON one framework product receives for a scenario.
func proofScenarioCase(spec *designmodels.WorkflowSpec, scenario ProofScenario) (map[string]any, error) {
	baseMoment := proofBaseMoment()
	feeds, err := proofFeedAnswers(spec, scenario.ID)
	if err != nil {
		return nil, err
	}
	answers := map[string]any{
		"connectors": proofConnectorAnswers(spec, scenario.ID),
		"models":     map[string]any{"*": proofModelAnswers(spec, scenario.ID)},
		"feeds":      feeds,
		"approval":   "approved",
	}
	if scenario.ID == proofScenarioOutputRefused {
		answers["email"] = map[string]any{"fails": map[string]any{"code": "send_failed", "message": "the email was refused"}}
	}
	if scenario.ID == proofScenarioApprovalRejected {
		answers["approval"] = "rejected"
	}
	if scenario.ID == proofScenarioApprovalTimedOut {
		answers["approval"] = "timed_out"
	}
	caseDocument := map[string]any{
		"schema_version": proofJSONSchemaVersion,
		"id":             proofScenarioIDPrefix + scenario.ID,
		"nodes_total":    len(spec.Nodes),
		"answers":        answers,
	}
	switch scenario.ID {
	case proofScenarioRepeatRun:
		caseDocument["runs"] = []any{
			map[string]any{"run_id": proofRunID(baseMoment, 1), "now": baseMoment.Format(time.RFC3339)},
			map[string]any{"run_id": proofRunID(baseMoment.Add(time.Hour), 2), "now": baseMoment.Add(time.Hour).Format(time.RFC3339)},
		}
		caseDocument["now"] = baseMoment.Format(time.RFC3339)
	case proofScenarioHours24:
		times := proof24HourFireTimes(spec)
		runs := []any{}
		for index, moment := range times {
			runs = append(runs, map[string]any{"run_id": proofRunID(moment, index+1), "now": moment.UTC().Format(time.RFC3339)})
		}
		caseDocument["runs"] = runs
		if len(times) > 0 {
			caseDocument["now"] = times[0].UTC().Format(time.RFC3339)
		}
	default:
		caseDocument["run_id"] = proofRunID(baseMoment, 1)
		caseDocument["now"] = baseMoment.Format(time.RFC3339)
	}
	return caseDocument, nil
}

func proofBaseMoment() time.Time {
	return time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
}

func proofRunID(moment time.Time, index int) string {
	return "run-" + moment.UTC().Format("20060102T150405") + fmt.Sprintf("-%06x", index)
}

func proofFeedXML(items bool) string {
	if !items {
		return `<?xml version="1.0"?><rss version="2.0"><channel></channel></rss>`
	}
	return `<?xml version="1.0"?><rss version="2.0"><channel><item><title>` + ProofSampleNewsTitle +
		`</title><link>` + ProofSampleNewsLink + `</link><pubDate>Mon, 04 Jan 2027 09:00:00 GMT</pubDate></item></channel></rss>`
}

// proofFeedAnswers answers every read of a scenario: the sample feed, an empty feed or a failure for every URL, plus
// the JSON list and item answers of each http.read_each step (except when the source fails, so every read fails).
func proofFeedAnswers(spec *designmodels.WorkflowSpec, scenarioID string) (map[string]any, error) {
	if scenarioID == proofScenarioSourceFails {
		return map[string]any{"*": map[string]any{"fails": map[string]any{"code": "fetch_failed", "message": "news source is down"}}}, nil
	}
	feeds, err := definitions.ReadEachSampleFeeds(spec, scenarioID == proofScenarioEmptyInput)
	if err != nil {
		return nil, err
	}
	feeds["*"] = map[string]any{
		"status": 200, "headers": map[string]any{"content-type": "application/rss+xml"},
		"body": proofFeedXML(scenarioID != proofScenarioEmptyInput),
	}
	return feeds, nil
}

func proofConnectorAnswers(spec *designmodels.WorkflowSpec, scenarioID string) map[string]any {
	answers := map[string]any{}
	for _, node := range spec.Nodes {
		if node.Kind != designmodels.NodeKindAction || node.Uses == "" {
			continue
		}
		connector, operation, ok := definitions.SplitUses(node.Uses)
		if !ok {
			continue
		}
		key := connector + "." + operation
		if scenarioID == proofScenarioSourceFails && node.Effects != designmodels.NodeEffectExternalWrite && node.Effects != designmodels.NodeEffectWrite {
			answers[key] = []any{map[string]any{"fails": map[string]any{"code": "fetch_failed", "message": "news source is down"}}}
			continue
		}
		answers[key] = []any{map[string]any{"returns": proofSampleOutputForNode(spec, node, scenarioID == proofScenarioEmptyInput)}}
	}
	return answers
}

func proofModelAnswers(spec *designmodels.WorkflowSpec, scenarioID string) []any {
	answers := []any{}
	for _, node := range spec.Nodes {
		if !isProofModelNode(node) {
			continue
		}
		answers = append(answers, map[string]any{"returns": proofModelAnswer(spec, node, scenarioID)})
	}
	if len(answers) == 0 {
		answers = append(answers, map[string]any{"returns": map[string]any{"text": "Summary of " + ProofSampleNewsTitle}})
	}
	return answers
}

// isProofModelNode reports whether a node calls a model.
func isProofModelNode(node designmodels.SpecNode) bool {
	return node.Kind == designmodels.NodeKindLLM || node.Kind == designmodels.NodeKindAgent ||
		node.Block == "text.write" || node.Block == "agent.task"
}

// proofModelAnswer builds the canned model answer of one node.
func proofModelAnswer(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, scenarioID string) map[string]any {
	answer := map[string]any{"text": "Summary of " + ProofSampleNewsTitle}
	isModelBlock := node.Block == "text.write" || node.Block == "agent.task"
	if isModelBlock && node.Out.Schema == "" {
		answer["json"] = map[string]any{"text": answer["text"]}
	}
	if node.Out.Schema != "" {
		if schema, found := spec.Schemas[node.Out.Schema]; found && schema.Type == "object" {
			answer["text"] = definitions.FitSampleText("Summary of "+ProofSampleNewsTitle, schema.Properties["text"], node.ID)
			answer["json"] = proofSampleValue(schema, node.ID, scenarioID == proofScenarioEmptyInput)
		}
	}
	return answer
}

func proofSampleOutputForNode(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, empty bool) any {
	if node.Out.Schema != "" {
		if schema, found := spec.Schemas[node.Out.Schema]; found {
			return proofSampleValue(schema, node.ID, empty)
		}
	}
	return map[string]any{"items": []any{}, "simulated": true}
}

func proofSampleValue(schema designmodels.JSONSchemaSubset, key string, empty bool) any {
	if len(schema.Enum) > 0 {
		return schema.Enum[0]
	}
	switch schema.Type {
	case "object":
		return proofSampleObject(schema, key, empty)
	case "array":
		return proofSampleArray(schema, key, empty)
	case "string":
		return proofSampleString(schema, key)
	case "integer", "number":
		return 0
	case "boolean":
		return false
	}
	return nil
}

func proofSampleObject(schema designmodels.JSONSchemaSubset, key string, empty bool) map[string]any {
	object := map[string]any{}
	for name, property := range schema.Properties {
		object[name] = proofSampleValue(property, key, empty)
	}
	return object
}

func proofSampleArray(schema designmodels.JSONSchemaSubset, key string, empty bool) []any {
	if empty || schema.Items == nil {
		return []any{}
	}
	return []any{proofSampleValue(*schema.Items, key, empty)}
}

func proofSampleString(schema designmodels.JSONSchemaSubset, key string) string {
	switch schema.Format {
	case "date-time":
		return "2027-01-04T09:00:00.000Z"
	case "date":
		return "2027-01-04"
	case "uri":
		return ProofSampleNewsLink
	case "email":
		return "person@example.com"
	}
	return definitions.FitSampleText(ProofSampleNewsTitle, schema, key)
}

func countProof24HourRuns(spec *designmodels.WorkflowSpec) int {
	return len(proof24HourFireTimes(spec))
}

func cronParseSchedule(text string) (types.Schedule, error) { return cron.Parse(text) }
func cronLoadZone(name string) (*time.Location, error)      { return cron.LoadZone(name) }
func cronNextFireTimes(schedule types.Schedule, location *time.Location, from, to time.Time) []time.Time {
	return cron.NextFireTimes(schedule, location, from, to)
}

// proof24HourFireTimes lists the scheduled fire times in the 24 hours after the proof base moment. A workflow
// without a schedule runs once.
func proof24HourFireTimes(spec *designmodels.WorkflowSpec) []time.Time {
	base := proofBaseMoment()
	scheduleText := simulationTriggerScheduleText(spec.Trigger)
	if scheduleText == "" {
		return []time.Time{base}
	}
	schedule, err := cronParseSchedule(scheduleText)
	if err != nil {
		return []time.Time{base}
	}
	zoneName := strings.TrimSpace(spec.Trigger.Timezone)
	if zoneName == "" {
		zoneName = "UTC"
	}
	location, err := cronLoadZone(zoneName)
	if err != nil {
		location, err = cronLoadZone("UTC")
		if err != nil {
			return []time.Time{base}
		}
	}
	fires := cronNextFireTimes(schedule, location, base, base.Add(24*time.Hour))
	if len(fires) == 0 {
		return []time.Time{base}
	}
	return fires
}

// productProofRunner runs one product's --proof mode and parses its JSON outcome line.
type productProofRunner struct {
	nodeRunner       types.NodeRunner
	program          shared.ProductProgram
	projectDirectory string
	pythonProgram    string
	timeout          time.Duration
}

// RunOnce writes the scenario's shared proof case and runs the product program in --proof mode.
func (runner *productProofRunner) RunOnce(ctx context.Context, scenario ProofScenario) (ProofOutcome, error) {
	caseDirectory, err := os.MkdirTemp("", "forge-proof-case-")
	if err != nil {
		return ProofOutcome{}, err
	}
	defer os.RemoveAll(caseDirectory)
	casePath, err := writeProofScenarioCase(caseDirectory, scenario)
	if err != nil {
		return ProofOutcome{}, err
	}
	timeout := runner.timeout
	if timeout <= 0 {
		timeout = DefaultProofTimeout
	}
	request := types.NodeRunRequest{
		Directory: runner.program.DirectoryIn(runner.projectDirectory),
		Arguments: runner.program.TestArguments(casePath),
		Timeout:   timeout,
	}
	if runner.program.Runtime == shared.RuntimePython {
		request.Program = runner.pythonProgram
	}
	result, runError := runner.nodeRunner.Run(ctx, request)
	if runError != nil {
		return ProofOutcome{}, runError
	}
	return proofOutcomeFromResult(result), nil
}

// writeProofScenarioCase writes the scenario's case JSON and returns its path.
func writeProofScenarioCase(caseDirectory string, scenario ProofScenario) (string, error) {
	casePath := filepath.Join(caseDirectory, "case.json")
	encoded, err := json.Marshal(scenario.Case)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(casePath, encoded, 0o600); err != nil {
		return "", err
	}
	return casePath, nil
}

// proofOutcomeFromResult reads the product's proof outcome line, or reports why there was none.
func proofOutcomeFromResult(result types.NodeRunResult) ProofOutcome {
	outcome, ok := parseProofOutcome(string(result.Stdout))
	if !ok {
		detail := strings.TrimSpace(string(result.Stderr))
		if detail == "" {
			detail = strings.TrimSpace(string(result.Stdout))
		}
		if detail == "" {
			detail = fmt.Sprintf("the product exited %d without a proof outcome line", result.ExitCode)
		}
		return ProofOutcome{Status: proofStatusNotDone, Reason: detail}
	}
	if outcome.Status == proofStatusNotDone && !outcome.Unsupported {
		outcome.NotInstalled = true
	}
	return outcome
}

// parseProofOutcome reads the last JSON outcome line the product printed.
func parseProofOutcome(stdout string) (ProofOutcome, bool) {
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var parsed struct {
			Status                string              `json:"status"`
			Framework             string              `json:"framework"`
			FrameworkSteps        int                 `json:"framework_steps"`
			Agents                []string            `json:"agents"`
			Tokens                int                 `json:"tokens"`
			Branches              map[string][]string `json:"branches"`
			ConditionalRoutes     map[string][]string `json:"conditional_routes"`
			GraphNodes            []string            `json:"graph_nodes"`
			GraphEdges            [][]string          `json:"graph_edges"`
			ResumedAfterApproval  bool                `json:"resumed_after_approval"`
			RerunSteps            []string            `json:"rerun_steps"`
			NodesRun              int                 `json:"nodes_run"`
			NodesSkipped          int                 `json:"nodes_skipped"`
			FailedNode            string              `json:"failed_node"`
			ErrorCode             string              `json:"error_code"`
			Reason                string              `json:"reason"`
			Sends                 []ProofSend         `json:"sends"`
			FailureLogs           int                 `json:"failure_logs"`
			Outputs               map[string]any      `json:"outputs"`
			Runs                  []ProofRunOutcome   `json:"runs"`
			AgentProofChecked     bool                `json:"agent_proof_checked"`
			AgentToolsOnlyAllowed bool                `json:"agent_tools_only_allowed"`
			AgentStoppedAtLimit   bool                `json:"agent_stopped_at_limit"`
			Unsupported           bool                `json:"unsupported"`
		}
		if err := json.Unmarshal([]byte(line), &parsed); err != nil {
			continue
		}
		return ProofOutcome{
			Status: parsed.Status, Framework: parsed.Framework, FrameworkSteps: parsed.FrameworkSteps,
			Agents: parsed.Agents, Tokens: parsed.Tokens,
			Branches: parsed.Branches, ConditionalRoutes: parsed.ConditionalRoutes, GraphNodes: parsed.GraphNodes, GraphEdges: parsed.GraphEdges,
			ResumedAfterApproval: parsed.ResumedAfterApproval, RerunSteps: parsed.RerunSteps,
			NodesRun: parsed.NodesRun, NodesSkipped: parsed.NodesSkipped, FailedNode: parsed.FailedNode,
			ErrorCode: parsed.ErrorCode, Reason: parsed.Reason, Sends: parsed.Sends, FailureLogs: parsed.FailureLogs,
			Outputs: parsed.Outputs, Runs: parsed.Runs, Unsupported: parsed.Unsupported,
			AgentProofChecked: parsed.AgentProofChecked, AgentToolsOnlyAllowed: parsed.AgentToolsOnlyAllowed,
			AgentStoppedAtLimit: parsed.AgentStoppedAtLimit,
		}, true
	}
	return ProofOutcome{}, false
}

// productRunnerFor picks the Node or Python proof runner of one product program.
func (service *proofService) productRunnerFor(ctx context.Context, framework string, program shared.ProductProgram, specHash string) ProductRunner {
	switch program.Runtime {
	case shared.RuntimeNode:
		return &productProofRunner{
			nodeRunner: service.dependencies.NodeRunner, program: program,
			projectDirectory: service.settings.ProjectDirectory, timeout: service.settings.Timeout,
		}
	case shared.RuntimePython:
		return &productProofRunner{
			nodeRunner: service.dependencies.NodeRunner, program: program,
			projectDirectory: service.settings.ProjectDirectory, pythonProgram: service.pythonProgramFor(ctx, framework),
			timeout: service.settings.Timeout,
		}
	case shared.RuntimeN8n:
		return &n8nProofRunner{
			store: service.dependencies.ProjectFileStore, container: service.dependencies.N8nContainer, specHash: specHash,
		}
	}
	return unavailableProofRunner{framework: framework}
}

// pythonProgramFor resolves the product's own Python: the environment checker's ready Python, else its .venv path.
func (service *proofService) pythonProgramFor(ctx context.Context, framework string) string {
	if service.settings.PythonProgram != "" {
		return service.settings.PythonProgram
	}
	if service.dependencies.ProductEnvironmentChecker != nil {
		environment, err := service.dependencies.ProductEnvironmentChecker.CheckProductEnvironment(
			ctx, types.ProductEnvironmentRequest{Framework: framework})
		if err == nil && environment.Status == types.ProductEnvironmentReady && environment.PythonPath != "" {
			return environment.PythonPath
		}
	}
	target := sharedmodelsTarget(framework)
	program, err := shared.ProductProgramFor(&target)
	if err != nil {
		return pythonProgramName
	}
	environmentProgram := program.EnvironmentProgramIn(service.settings.ProjectDirectory)
	if _, statErr := os.Stat(environmentProgram); statErr == nil {
		return environmentProgram
	}
	return pythonProgramName
}

// unavailableProofRunner marks a framework whose proof runner belongs to a later slice as not done.
type unavailableProofRunner struct {
	framework string
}

func (runner unavailableProofRunner) RunOnce(context.Context, ProofScenario) (ProofOutcome, error) {
	name := verifymodels.ProofProductName(runner.framework)
	if runner.framework == intakemodels.FrameworkN8n {
		return ProofOutcome{Status: proofStatusNotDone, Reason: "not done: n8n proof runner is not available yet"}, nil
	}
	return ProofOutcome{Status: proofStatusNotDone, NotInstalled: true, Reason: "not done: " + name + " is not installed"}, nil
}
