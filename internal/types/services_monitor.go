package types

import (
	"context"
	"io"
	"log/slog"
	"time"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
)

// FailureNotificationRequest is a finished run and, when the monitors gave one, their report.
type FailureNotificationRequest struct {
	Outcome deploymodels.RunOutcome
	Report  *monitormodels.MonitorReport // nil when CheckMonitors gave none
}

// DiagramSectionView is the "Workflow diagram" section of the page. A nil pointer means no section.
type DiagramSectionView struct {
	Note        string // "" when the diagram is shown
	Intro       string
	Source      string
	Nodes       []DiagramNodeRowView
	Connections []DiagramConnectionRowView
}

// ReportRenderService turns a verification report into a self-contained HTML page.
type ReportRenderService interface {
	RenderHTML(report *verifymodels.VerifyReport) ([]byte, error)
	RenderReportFile(options ReportRenderOptions) (RenderedReportFile, error)
}

// NorthStarProject holds the existing read repositories of one project folder.
type NorthStarProject struct {
	ProjectRepository    ProjectRepository    // S03: FindProjectState, ProjectStateExists
	ReportRepository     ReportRepository     // S21: FindLatestReport
	DeploymentRepository DeploymentRepository // S51: FindDeployment
	RunRepository        RunRepository        // S51: ListRunIndexEntries
	AcceptanceRepository AcceptanceRepository // S49: FindAcceptanceLabels
}

// NorthStarService measures the verified-and-kept rate of one or more project folders.
type NorthStarService interface {
	// MeasureNorthStar reads every folder and returns the measurement. The request must be validated.
	MeasureNorthStar(request requests.NorthStarRequest) (*monitormodels.NorthStarResult, error)
}

// FailureNotificationResult lists the notifications this call appended.
type FailureNotificationResult struct {
	Recorded []monitormodels.Notification // the lines newly appended, in order
}

// ReportRenderOptions are the optional paths of `forge report`.
type ReportRenderOptions struct {
	ReportFile      string // project-store path of a report JSON
	ReportFileGiven bool   // --file was on the command line (even empty)
	OutputFile      string // project-store path of the page
	OutputFileGiven bool   // --out was on the command line (even empty)
}

// DiagramNodeRowView is one row of the steps table.
type DiagramNodeRowView struct {
	ID, Kind, Effects string
	Gate              string // "yes" or "no"
}

// FailureNotificationQueryService hands the notifications the user has not seen yet to the commands.
type FailureNotificationQueryService interface {
	// TakeUnseenNotifications returns up to 20 unseen notifications in file order and marks them seen (R20-R22).
	TakeUnseenNotifications(ctx context.Context) ([]monitormodels.Notification, error)
}

// FailureNotificationService applies the intent's failure_policy to a finished run.
type FailureNotificationService interface {
	// NotifyAfterRun records one local notification for each policy event that happened (R07-R13).
	NotifyAfterRun(ctx context.Context, request FailureNotificationRequest) (FailureNotificationResult, error)
}

// DiagramConnectionRowView is one row of the connections table.
type DiagramConnectionRowView struct{ From, To string }

// RenderedReportFile says where the page was written.
type RenderedReportFile struct {
	OutputPath  string // store-relative
	DisplayPath string // filepath.Join(store.RootDirectory(), OutputPath)
	Verdict     string // the report verdict as stored (redacted)
	// FrameworkChain is the chain of saved framework checks and FrameworkProven says every stage ended ok.
	FrameworkChain  string
	FrameworkProven bool
}

// NorthStarProjectOpener builds the read-only repositories of one project folder.
type NorthStarProjectOpener interface {
	OpenNorthStarProject(projectDirectory string) NorthStarProject
}

// FailureNotificationDependencies are the repositories, clock and logger the service uses. Nothing here can
// reach outside the process (R15).
type FailureNotificationDependencies struct {
	IntentRepository       IntentRepository       // S04
	RunRepository          RunRepository          // S51
	NotificationRepository NotificationRepository // S81
	Clock                  func() time.Time
	Logger                 *slog.Logger
}

// MonitorService checks the live workflow's monitors (06-contracts.md §5).
type MonitorService interface {
	// CheckMonitors captures new run failures as regression fixtures, runs the five checks, writes alerts and
	// returns the report. A tripped check returns the report together with ErrMonitorTripped (exit 6).
	CheckMonitors(ctx context.Context) (monitormodels.MonitorReport, error)
}

// ClaimRecheckRequest says which claims to re-check.
type ClaimRecheckRequest struct {
	All bool // re-check every claim that is not rejected
}

// ClaimRecheckItem is the outcome for one re-checked claim.
type ClaimRecheckItem struct {
	ClaimID    string
	Facet      string
	DueReason  string // ClaimDueReason...
	Outcome    string // ClaimRecheckOutcome...
	Reason     string // only for unconfirmed: invalid_output:<path>, no_claim_returned, stopped:<reason>, timeout, not_verified:<status>, stale_source
	OldText    string
	NewText    string   // only for changed
	BoundNodes []string // spec order
}

// MonitorDependencies are what the monitors read and write. None may be nil.
type MonitorDependencies struct {
	DeploymentRepository        DeploymentRepository        // S51
	RunRepository               RunRepository               // S51
	IntentRepository            IntentRepository            // S04
	ReportRepository            ReportRepository            // S21
	AlertRepository             AlertRepository             // S55
	RegressionFixtureRepository RegressionFixtureRepository // S55
	JudgeAdapter                JudgeAdapter                // S07/S18
	SecretScanner               SecretScanner               // S13
	SpecRepository              SpecRepository              // the models the workflow names (D40)
	CostService                 CostService                 // prices the model calls of a span (D40)
	PromptContext               JudgePromptContext          // task card and level of judge calls
	Clock                       func() time.Time
	Logger                      *slog.Logger
}

// ClaimRecheckResult is what one re-check did.
type ClaimRecheckResult struct {
	TotalClaims       int
	Items             []ClaimRecheckItem // claims.jsonl order
	ChangedClaims     []string           // claims order
	UnconfirmedClaims []string           // claims order
	SpecFound         bool
	Impact            *designmodels.ImpactAnalysis // nil unless a claim changed and a spec exists
	Plan              *designmodels.ReverifyPlan   // same
}

// ClaimRecheckService re-researches and re-verifies research claims that are due.
type ClaimRecheckService interface {
	// RecheckClaims re-checks due claims (or all with request.All), saves them and records changes in the audit log.
	RecheckClaims(ctx context.Context, request ClaimRecheckRequest) (ClaimRecheckResult, error)
	// RecheckBeforeDeploy re-checks due claims and returns ErrClaimsBlockDeploy when deploying would be unsafe.
	RecheckBeforeDeploy(ctx context.Context) (ClaimRecheckResult, error)
}

// MonitorSettings come from the deploy settings and the judge config.
type MonitorSettings struct {
	RunTimeout time.Duration // S51 DeploySettings.RunTimeout; 0 or less makes latency unknown
	JudgeModel string        // the model value S48 passes in JudgeRequest.Model
	// LoginModel is the model of `forge login`. Its price limits tokens without a price when the workflow names no
	// model with a price (D40).
	LoginModel string
	// HighestPricePerMillionUSD is the highest list price Forge knows, the last fallback of that limit. Tokens
	// without a price are never counted as free. 0 means no price is known.
	HighestPricePerMillionUSD float64
}

// MonitorThresholds are the limits of D04.
type MonitorThresholds struct {
	MinimumSuccessRate          float64 // 0.95; range (0, 1]
	WindowRuns                  int     // 20; range 1..1000
	MinimumRunsForRates         int     // 5; range 1..WindowRuns
	LatencyFractionOfRunTimeout float64 // 0.8; range (0, 1]
	CostWarningFraction         float64 // 0.8; range (0, 1)
	AllowedDriftDrop            float64 // 0.10; range [0, 1)
	DriftSamples                int     // 5; range 1..20
	MaxFixturesPerCheck         int     // 20; range 1..100
}

// ClaimRecheckDependencies groups what the service uses (all required).
type ClaimRecheckDependencies struct {
	PhaseService         PhaseService         // S03: CurrentState (gates), AppendAudit, ListAudit
	IntentService        IntentService        // optional: loads the signed intent for the task card
	ProfileService       ProfileService       // S08
	CoreAdapter          CoreAdapter          // S07
	EventSink            EventSink            // S07 EventLogService in production (adds cost)
	QuoteVerifierService QuoteVerifierService // S31
	ResearchRepository   ResearchRepository   // S06
	SpecService          SpecService          // S05
	SpecDiffService      SpecDiffService      // S52
}

// CandidateServices are the services that act on one workspace (D02).
type CandidateServices struct {
	PhaseService         PhaseService         // S03
	SpecService          SpecService          // S05
	SpecRepository       SpecRepository       // S05
	SpecLintService      SpecLintService      // the lint rules, on the workspace spec
	BuildService         BuildService         // S46
	VerifyService        VerifyService        // S54
	SimulationService    SimulationService    // S44
	SimulationRepository SimulationRepository // S44
	LockRepository       LockRepository       // S14, on the workspace project store
}

// ClaimRecheckSettings are plain values from wiring.
type ClaimRecheckSettings struct {
	WorkingDirectory string
	CallTimeout      time.Duration // 0 = defaultClaimRecheckCallTimeout
	TokenBudget      int           // 0 = the researcher profile's TokenBudget
	RandomSource     io.Reader     // nil = crypto/rand.Reader; tests give a failing reader for run ids
}

// UpdateRequest is the input of an update.
type UpdateRequest struct {
	Change        string
	TriggerKind   string   // "" = user_request
	TriggerDetail string   // "" = the change on one line, cut to 500 characters
	ChangedClaims []string // from --claims C7,C12 or a later caller; S52 then plans stale_claim
}

// UpdateService ships a change to a deployed workflow through the PRD §8.2 path.
type UpdateService interface {
	// Update is the contract method: UpdateWithRequest with trigger user_request.
	Update(ctx context.Context, change string, prompter Prompter) (monitormodels.UpdateResult, error)
	// UpdateWithRequest is `forge update "<change>"`: build, verify and shadow a candidate, then start its canary.
	UpdateWithRequest(ctx context.Context, request UpdateRequest, prompter Prompter) (monitormodels.UpdateResult, error)
	// CheckUpdate is `forge update --check`: wait, promote or roll the canary back.
	CheckUpdate(ctx context.Context) (monitormodels.UpdateResult, error)
	// AbortUpdate is `forge update --abort`: stop the update and put the previous version back when needed.
	AbortUpdate(ctx context.Context) (monitormodels.UpdateResult, error)
	// ReinstallLiveVersion is `forge update --reinstall`: deploy the version `forge rollback` made live (R44–R47), or
	// install the Python packages of the deployed version again when only those are missing.
	ReinstallLiveVersion(ctx context.Context, prompter Prompter) (monitormodels.UpdateResult, error)
}

// UpdateDependencies are the live-side services. None may be nil, except LiveProbeService (S77 R31).
type UpdateDependencies struct {
	PhaseService                PhaseService                // S03, live
	SpecService                 SpecService                 // S05, live
	DeploymentRepository        DeploymentRepository        // S51
	DeployService               RestoringDeployService      // S51; it never checks the framework, so a restore is never refused
	FrameworkChangeService      FrameworkChangeService      // refuses an update before live is touched
	VersionService              VersionService              // S56
	VersionRepository           VersionRepository           // S56 (FindLivePointer, FindVersionMeta)
	SpecDiffService             SpecDiffService             // S52
	MonitorService              MonitorService              // S55
	RegressionFixtureRepository RegressionFixtureRepository // S55
	LockRepository              LockRepository              // S14, live project store
	ProfileService              ProfileService              // S08
	CoreAdapter                 CoreAdapter                 // S07
	EventSink                   EventSink                   // S07 EventLogService
	WorkspaceRepository         UpdateWorkspaceRepository   // D21
	StateLock                   LockingFileStore            // the live .forge folder; an install holds its lock
	CandidateFactory            CandidateServicesFactory
	ShadowRunService            ShadowRunService
	ProductEnvironmentService   ProductEnvironmentService // asks before an update installs Python packages, and repairs live's
	LiveProbeService            LiveProbeService          // S77; optional: nil fails an update only when a read node must be probed (R31)
	Logger                      *slog.Logger
	CurrentTime                 func() time.Time
	RandomSource                io.Reader
}

// StatusView is the symbol, word and CSS class of a status.
type StatusView struct{ Symbol, Word, ClassName string }

// ReportPageView is the data the HTML report template renders.
type ReportPageView struct {
	Workflow, SpecHash, CreatedAt, MandatoryLayers string
	Verdict                                        StatusView
	VerdictMeaning                                 string // "" for pass and pass_with_warnings
	ShowBanner                                     bool
	JudgeFellBack                                  bool
	Attention                                      []AttentionItemView
	Ladder                                         []LadderRowView
	LayerSections                                  []LayerSectionView
	BuildCost, MonthlyCost                         string
	LegacyBuildCost                                string              // "" when no older Forge recorded a cost
	Diagram                                        *DiagramSectionView // nil means no "Workflow diagram" section
}

// AttentionItemView is one item in the report attention list.
type AttentionItemView struct {
	Subject string
	Status  StatusView
	Message string
}

// LadderRowView is one row of the verification ladder.
type LadderRowView struct {
	LayerID, Name string
	Status        StatusView
	Mandatory     string
	Summary       string
}

// LayerSectionView is one layer section of the report.
type LayerSectionView struct {
	LayerID, Name string
	Nodes         []NodeRowView
	Edges         []EdgeRowView
	Simulation    *SimulationView
	Criteria      []CriterionRowView
	Notes         []string
	Agreement     string // "0.88" | "not measured" | "" when the layer is not L4
}

// NodeRowView is one node row in a layer section.
type NodeRowView struct {
	ID, Kind string
	Status   StatusView
	Metrics  []string
	Failures []string
}

// EdgeRowView is one edge row in a layer section.
type EdgeRowView struct {
	From, To string
	Status   StatusView
	Failures []string
}

// SimulationView is the simulation part of a layer section.
type SimulationView struct {
	RunID, Window string
	Ledger        []string
	Failures      []string
	Proof         *ProofSheetView
}

// ProofSheetView is the S06 proof sheet shown in the report.
type ProofSheetView struct {
	Header         string
	Product        string
	Framework      string
	FrameworkSteps int
	Rows           []ProofRowView
	Notes          []string
}

// ProofRowView is one proof sheet row shown in the report.
type ProofRowView struct {
	ID, Label, Status, StatusText, Detail string
	Passed                                bool
}

// CriterionRowView is one L4 criterion row in a layer section.
type CriterionRowView struct {
	ID     string
	Status StatusView
	Note   string
}

// ClaimRecheckOutputClaim is the one claim the researcher wrote. Forge sets every other field.
type ClaimRecheckOutputClaim struct {
	Fact      string                     `json:"fact"`
	Meaning   string                     `json:"meaning"`
	Level     string                     `json:"level"`
	Sources   []ClaimRecheckOutputSource `json:"sources"`
	AppliesTo []string                   `json:"applies_to"`
}

// ClaimRecheckOutputSource is one source of the answered claim.
type ClaimRecheckOutputSource struct {
	URL       string `json:"url"`
	Quote     string `json:"quote"`
	Published string `json:"published"`
	Primary   bool   `json:"primary"`
}

// DueClaim is one claim that needs a re-check and why.
type DueClaim struct {
	Claim      researchmodels.Claim
	Reason     string   // ClaimDueReason...
	BoundNodes []string // RateLimitBoundNodes
	Position   int      // index in the saved claims, so a save puts the claim back in its place
}
