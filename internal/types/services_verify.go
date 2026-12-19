package types

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
)

// FixBudget is the budget of one loop.
type FixBudget struct {
	MaxTries    int
	TokenBudget int
}

// EvalSetGenerator builds a new eval set for one llm node (golden by the core, adversarial in Go).
type EvalSetGenerator interface {
	GenerateEvalSet(ctx context.Context, request EvalGenerationRequest) (*verifymodels.EvalSet, error)
}

// LintBuildStateReader reads the project state. PhaseService satisfies it.
type LintBuildStateReader interface {
	CurrentState() (*sharedmodels.ProjectState, error)
}

// FixBudgetUsage is what the loop has spent.
type FixBudgetUsage struct {
	TriesUsed   int
	TokensUsed  int
	InfraReruns int
}

// OutcomeCheckEventData is the data of one outcome_check event: a state check on the final state of one agent eval run.
// It is S07's payload struct for that type.
type OutcomeCheckEventData = OutcomeCheckPayload

// EvalGenerationRequest is everything golden generation needs about one node.
type EvalGenerationRequest struct {
	Spec   *designmodels.WorkflowSpec
	Node   designmodels.SpecNode
	Intent *intakemodels.IntentContract
	Claims []researchmodels.Claim // already filtered: verified, not stale, applies to the node
	Model  string                 // passed to AgentRunRequest.Model
	// WorkingDirectory is the absolute project folder, sent as AgentRunRequest.WorkingDirectory (the sidecar
	// core refuses a relative one). The service fills it from LLMEvalSettings.ProjectDirectory.
	WorkingDirectory string
}

// AcceptanceService shows the user a sample of a simulation's outputs and records their labels and the gate.
type AcceptanceService interface {
	// CollectAcceptance asks about every sample of one simulation run, saves the labels and records the
	// simulation_accepted gate. A blank run id means the L3 run of the latest verify report.
	CollectAcceptance(ctx context.Context, simulationRunID string, prompter Prompter) (verifymodels.AcceptanceResult, error)
}

// LabelEvalCaseService turns the user's acceptance labels into eval cases of the llm node behind each output.
type LabelEvalCaseService interface {
	// ExtendEvalSets adds or updates one eval case per usable label and returns what changed.
	ExtendEvalSets(ctx context.Context) (verifymodels.LabelEvalCaseResult, error)
}

// AgentEvalRunner runs one agent node on one eval case in a sandbox with no live writes and appends the run's events
// through the event log under runID, in the producer-contract order of S54 §4.4 (D20). S58's
// NewAgentSDKEvalRunner satisfies it by its method set; S54 never names S58's type, and S58 never names this one.
type AgentEvalRunner interface {
	RunAgentEval(ctx context.Context, spec *designmodels.WorkflowSpec, node designmodels.SpecNode, runID string, caseID string, caseInput json.RawMessage) error
}

// LLMEvalService evaluates one llm node on its eval set (06-contracts.md §5).
type LLMEvalService interface {
	// EvaluateNode runs every case of the node's eval set k times and returns the node's L1 result.
	EvaluateNode(ctx context.Context, nodeID string, k int) (verifymodels.NodeResult, error)
	// EnsureEvalSet returns the node's eval set, generating and saving it first when it does not exist.
	EnsureEvalSet(ctx context.Context, nodeID string) (*verifymodels.EvalSet, error)
}

// Subgoal is one thing the agent is meant to achieve. The judge maps each step to one of them.
type Subgoal struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// VerifyService runs the verification ladder (06-contracts.md §5).
type VerifyService interface {
	Verify(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, error)
	RunVerification(ctx context.Context, request requests.VerifyRequest) (VerifyOutcome, error)
}

// FixLoopService runs verify and, on a failure, lets the builder repair the failing node within a budget.
type FixLoopService interface {
	// VerifyUntilGreen runs the loop with the configured tries and returns the last report and the blocked report.
	VerifyUntilGreen(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, *verifymodels.BlockedReport, error)
	// RunFixLoop runs verify, repairs failing nodes until the request passes or the budget is spent.
	RunFixLoop(ctx context.Context, request FixLoopRequest) (FixLoopOutcome, error)
}

// AgentTrajectory is one recorded run of an agent node.
type AgentTrajectory struct {
	RunID       string
	CaseID      string // fixture or simulation case, for messages
	Steps       []TrajectoryStep
	StopReason  string // S07: completed|max_turns|budget|aborted|error
	FinalText   string // the agent's own claim; never used for the outcome
	Outcome     TrajectoryOutcome
	InfraReason string // non-empty when the run could not be recorded
}

// VerifyOutcome is one finished verify run.
type VerifyOutcome struct {
	Report         *verifymodels.VerifyReport
	ReportPath     string // FORGE_DIR-relative, e.g. reports/verify-2026-11-28T09-00.json
	HTMLReportPath string // "" when no HTML writer is configured
	GateRecorded   bool   // verify_thresholds approved by this run
}

// AgentSDKEvalRunnerDependencies are what the eval runner needs. All are required (R31).
type AgentSDKEvalRunnerDependencies struct {
	TemplateFiles       fs.FS                                            // assets.AgentSDKTemplateFiles
	HashSpec            func(*designmodels.WorkflowSpec) (string, error) // SpecService.SpecHash
	NodeRunner          NodeRunner                                       // S34
	EventRepository     EventAppender                                    // EventLogService; where the run is recorded
	ProjectFileStore    FileStore                                        // reads a prompt file that ends in .md
	SandboxDirectory    string                                           // absolute, <FORGE_DIR>/sandbox/agent-eval
	FixturesDirectory   string                                           // absolute, <project>/tests/fixtures (S35 Q06)
	SDKModulesDirectory string                                           // absolute node_modules holding the D12 pins (Q09)
	LoginService        LoginService                                     // ADR 0008: the user's key, copied into the sandbox
	RunCostService      RunCostService                                   // prices the tokens the product saved (D40)
}

// LLMEvalSettings are paths and limits the wiring passes in. Both directories are absolute.
type LLMEvalSettings struct {
	ProjectDirectory string
	ForgeDirectory   string
	// CredentialsDirectory is the absolute folder of the user's credentials.json, given to the eval runner as
	// FORGE_CREDENTIALS_DIR; "" leaves the runner's default (its FORGE_DIR). ADR 0008.
	CredentialsDirectory string
	SampleTimeout        time.Duration // 0 → DefaultSampleTimeout
	GoldenCaseModel      string        // AgentRunRequest.Model for golden generation (Q04)
	// PythonProgram overrides the Python product's program for a python-family test run; "" uses the product's
	// environment when the checker says it is ready, else the product's environment path.
	PythonProgram             string
	ProductEnvironmentChecker ProductEnvironmentChecker
}

// VerifyHTMLWriter writes the HTML page of a saved report next to it and returns its path (S50).
type VerifyHTMLWriter interface {
	WriteHTMLReport(report *verifymodels.VerifyReport) (string, error)
}

// FixLoopRequest is one fix loop: the verify request and how many tries the builder gets.
type FixLoopRequest struct {
	Verify   requests.VerifyRequest
	MaxTries int // 0..10, or UseConfiguredFixTries
	// Prompter asks the person whether to raise thinking after two failed repairs; nil means no person and no raise.
	Prompter Prompter
}

// TrajectoryStep is one tool call, tool result or assistant message.
type TrajectoryStep struct {
	Index     int
	Kind      string
	ToolUseID string
	ToolName  string          // tool_call only
	Input     json.RawMessage // tool_call only
	IsError   bool            // tool_result only
	Text      string          // tool_result and assistant_text
}

// FastPathDecision says whether the L0-only fast path applies and, when not, why.
type FastPathDecision struct {
	Eligible bool
	Reasons  []string // eligible: the facts that made it eligible; not eligible: one per broken rule F1..F4
}

// VerifyDependencies are the services the ladder calls. Only HTMLWriter and AgentEvalRunner may be nil.
type VerifyDependencies struct {
	PhaseService          PhaseService          // S03
	SpecService           SpecService           // S05
	IntentRepository      IntentRepository      // S04
	LintService           SpecLintService       // S12 (with the S22 and S23 rules)
	CostService           CostService           // S22
	NodeTestService       L1RunnerService       // S42
	LLMEvalService        LLMEvalService        // S40
	TrajectoryEvalService TrajectoryEvalService // S41
	EvalRepository        EvalRepository        // S40; agent eval cases (R26)
	EventRepository       EventRepository       // S07; which agent-eval runs exist (R26)
	EventSink             EventSink             // S07 EventLogService; progress events (feature 012)
	EventRunID            func() string         // run id of progress events; nil skips them
	AgentEvalRunner       AgentEvalRunner       // S58, wired by S61; nil = score recorded runs only (R28)
	EdgeTestService       EdgeTestService       // S43
	SimulationService     SimulationService     // S44
	HolisticJudgeService  HolisticJudgeService  // S48
	TraceabilityService   TraceabilityService   // S47
	ReportRepository      ReportRepository      // S21
	HTMLWriter            VerifyHTMLWriter      // S50; nil = no HTML page
	// FrameworkChangeService checks the framework of a partial run, which starts no phase; required: nil makes every use an error.
	FrameworkChangeService FrameworkChangeService
	Clock                  func() time.Time
	Logger                 *slog.Logger
}

// FixLoopOutcome is how the loop ended.
type FixLoopOutcome struct {
	Verify            VerifyOutcome               // the last verify run (S54)
	Blocked           *verifymodels.BlockedReport // nil unless blocked
	BlockedReportPath string                      // FORGE_DIR-relative; "" unless blocked
	TriesUsed         int
	MaxTries          int
	TokensUsed        int
	TokenBudget       int
}

// TrajectoryOutcome is the state-based check on the final state, run by the source.
type TrajectoryOutcome struct {
	Checked bool
	Checks  []OutcomeCheck
}

// OutcomeCheck is one check of the final state.
type OutcomeCheck struct {
	Assertion string
	Passed    bool
	Message   string
}

// FixLoopDependencies are the services, adapters and stores the loop calls.
type FixLoopDependencies struct {
	VerifyService           VerifyService    // S54
	PhaseService            PhaseService     // S03
	PhaseRuns               PhaseRunReporter // keeps verify open in the events for the whole loop; nil without events
	SpecService             SpecService      // S05
	IntentService           IntentService    // S04
	ProfileService          ProfileService   // S08
	CoreAdapter             CoreAdapter      // S07 / S17
	EventSink               EventSink        // S07 EventLogService
	ProjectFileStore        FileStore        // for NewNodeBodyWriter (S46)
	BlockedReportRepository BlockedReportRepository
	DeploymentRepository    DeploymentRepository // S51; a canary or live deployment is never repaired in place
	Clock                   func() time.Time
	RandomSource            io.Reader // run id suffix; crypto/rand.Reader in wiring
	Logger                  *slog.Logger
	ConfigService           ProjectConfigService // reads models block / stronger model policy; nil skips
}

// AgentTrajectorySource records or loads the trajectories of one agent node.
type AgentTrajectorySource interface {
	CollectTrajectories(ctx context.Context, spec *designmodels.WorkflowSpec, node designmodels.SpecNode) ([]AgentTrajectory, error)
}

// HolisticJudgeService runs the L4 holistic judge on one completed simulation (PRD §10.4).
type HolisticJudgeService interface {
	// JudgeWorkflow returns only the L4 layer part of JudgeSimulation.
	JudgeWorkflow(ctx context.Context, simulationRunID string) (verifymodels.LayerResult, error)
	// JudgeSimulation judges one simulation run and returns the layer part plus what the report needs.
	JudgeSimulation(ctx context.Context, simulationRunID string) (HolisticJudgeOutcome, error)
}

// AgentEvalRunOutput is what one finished eval run left behind.
type AgentEvalRunOutput struct {
	HasStructuredOutput bool    // from the summary line
	Events              []Event // agent_events.jsonl, in file order
	WorkspaceFileCount  int     // files under workspace/ after the run
}

// TrajectoryEvalService evaluates one agent node (06-contracts.md §5).
type TrajectoryEvalService interface {
	EvaluateAgentNode(ctx context.Context, nodeID string) (verifymodels.NodeResult, error)
}

// HolisticJudgeOutcome is the judge's L4 layer part plus what the report needs about the judge.
type HolisticJudgeOutcome struct {
	Layer       verifymodels.LayerResult // Status, Criteria, Notes, JudgeHumanAgreement
	FellBack    bool
	ModelFamily string // adapters.ModelFamilyOpenAI | ModelFamilyAnthropic | "" when the judge never answered
	Attempts    int
	RecordPath  string // "judge/holistic/<id>.json"; "" when the judge was not called
	Usage       Usage
}

// FixLoopSettings are the budget and the builder's working folder.
type FixLoopSettings struct {
	Budget           FixBudget // from config.LoadFixConfig
	ProjectDirectory string    // absolute FORGE_PROJECT_DIR (builder working directory)
}

// HumanLabel is one human thumbs-up or thumbs-down on a simulation output.
type HumanLabel struct {
	OutputID string // ledger:<n> or failure:<fire_run_id>
	Accepted bool
}

// HumanLabelSource gives the human labels of one simulation run; none gives an empty list and no error.
type HumanLabelSource interface {
	FindHumanLabels(simulationRunID string) ([]HumanLabel, error)
}

// HolisticVerdict is a checked judge answer.
type HolisticVerdict struct {
	Criteria []HolisticCriterionVerdict
	Risks    []UnstatedExpectationRisk
	Outputs  []HolisticOutputRating
}

// HolisticCriterionVerdict is the judge's answer for one success criterion.
type HolisticCriterionVerdict struct {
	ID        string
	Status    sharedmodels.CheckStatus
	Evidence  string
	OutputIDs []string
}

// UnstatedExpectationRisk is something the user likely expects but did not write down, which the outputs put at risk.
type UnstatedExpectationRisk struct {
	Risk      string
	Evidence  string
	OutputIDs []string
}

// HolisticOutputRating says whether the user would find one output acceptable.
type HolisticOutputRating struct {
	OutputID   string
	Acceptable bool
	Reason     string
}

// FixTarget is the node the next try repairs and the failures that point at it.
type FixTarget struct {
	Layer     string
	NodeID    string
	NodeKind  string
	Failures  []sharedmodels.CheckFailure    // raw, before FixEvidenceFor
	Criterion *intakemodels.SuccessCriterion // L4 only
}
