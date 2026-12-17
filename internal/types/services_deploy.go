package types

import (
	"context"
	"io"
	"log/slog"
	"time"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
)

// ShipRuleMetric is one headline value with its name and direction.
type ShipRuleMetric struct {
	Name      string
	Direction string
	Available bool // false when the S66 rate had no denominator
	Value     float64
}

// ApprovalService lists the human approvals runs are waiting for and decides them (S27 §4.6, S51 R27–R30).
type ApprovalService interface {
	// ListPendingApprovals returns every pending entry of every run, oldest request first, payloads redacted.
	ListPendingApprovals() ([]deploymodels.PendingApproval, error)
	// DecideApproval changes one pending entry to approved or rejected. The caller holds the run lock.
	DecideApproval(decision deploymodels.ApprovalDecision) (deploymodels.ApprovalEntry, error)
	// PendingNodeIDs returns the nodes of the run whose approval is still pending (none when it asked for none).
	PendingNodeIDs(runID string) ([]string, error)
}

// ShipRuleOutcome is the verdict, reasons and comparisons of one ship-rule check.
type ShipRuleOutcome struct {
	Verdict     string   // ABVerdictShip or ABVerdictMustNotShip
	Reasons     []string // never nil
	Comparisons []benchmodels.ABMetricComparison
}

// RunQueryService reads the run index and one run's files for `forge runs` and `forge logs`.
type RunQueryService interface {
	// ListRuns returns the latest index entry of each run, newest started_at first, at most limit.
	ListRuns(limit int) ([]deploymodels.RunIndexEntry, error)
	// GetRunLog returns a run's index entries, run.json, trace spans and output, redacted.
	GetRunLog(runID string) (*deploymodels.RunLog, error)
}

// VersionSpecDiffer is the part of S52's SpecDiffService that the version store needs (D16).
type VersionSpecDiffer interface {
	Diff(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec) designmodels.SpecDiff
}

// LiveProbeService runs the live read probe.
type LiveProbeService interface {
	// ProbeLive probes the live project's read nodes (`forge probe`, `forge deploy --probe`).
	ProbeLive(ctx context.Context, request requests.ProbeRequest) (*deploymodels.LiveProbeRecord, error)
	// ProbeWorkspace probes a workspace project (the update flow), with connectors from the live project.
	ProbeWorkspace(ctx context.Context, target deploymodels.LiveProbeTarget) (*deploymodels.LiveProbeRecord, error)
}

// RecordVersionRequest asks for a new immutable version.
type RecordVersionRequest struct {
	SpecPath   string // FORGE_DIR-relative; "" = models.DefaultSpecPath
	ReportPath string // FORGE_DIR-relative, e.g. "reports/verify-2026-11-28T09-00.json"
	Bump       string // initial | major | minor | patch
	Trigger    deploymodels.VersionTrigger
}

// LiveProbeDependencies are what the live probe service uses. None may be nil.
type LiveProbeDependencies struct {
	SpecService         SpecService // S05, live
	LiveProbeRepository LiveProbeRepository
	NodeRunner          NodeRunner                       // S34
	ProjectFileStore    FileStore                        // live project root (src/probe.ts, connectors.json)
	ForgeFileStore      FileStore                        // FORGE_DIR root (workspace src/probe.ts)
	SecretScanner       SecretScanner                    // S13
	LookupEnvironment   func(name string) (string, bool) // os.LookupEnv in production
	// SecretEnvFileService adds the filled .env values to the probe's secrets and environment (feature 006). nil:
	// LookupEnvironment and Forge's own environment only.
	SecretEnvFileService SecretEnvFileService
	Logger               *slog.Logger
	CurrentTime          func() time.Time
	RandomSource         io.Reader // crypto/rand.Reader in production
}

// PromoteRequest asks to make a recorded version live.
type PromoteRequest struct {
	Version  string
	Evidence deploymodels.PromotionEvidence
}

// RollbackRequest asks to move the live pointer back. ToVersion "" means the default target (D14).
type RollbackRequest struct {
	ToVersion string
	Cause     string // user | monitor_trip
	Note      string // optional, at most 500 characters, no control characters
}

// VersionService keeps the immutable versions and the live pointer.
type VersionService interface {
	// RecordVersion stores the spec, report, lock and prompts as a new version that is never rewritten.
	RecordVersion(request RecordVersionRequest) (*deploymodels.WorkflowVersionMeta, error)
	// Promote makes a recorded version live when the promotion rule allows it.
	Promote(request PromoteRequest) (deploymodels.PromotionDecision, error)
	// CanPromote is the pure promotion rule (it delegates to the package-level CanPromote).
	CanPromote(candidate deploymodels.PromotionCandidate, live *verifymodels.VerifyReport) deploymodels.PromotionDecision
	// History lists every recorded version, newest first.
	History() (deploymodels.VersionHistory, error)
	// Rollback moves the live pointer back to a version that was live before.
	Rollback(request RollbackRequest) (deploymodels.LiveVersionChange, error)
}

// LiveProbeReport is the strict decode of the src/probe.ts JSON line (§4.6).
type LiveProbeReport struct {
	SchemaVersion int                   `json:"schema_version"`
	RunID         string                `json:"run_id"`
	SpecHash      string                `json:"spec_hash"`
	Version       string                `json:"version"`
	Status        string                `json:"status"`
	Nodes         []LiveProbeNodeReport `json:"nodes"`
}

// LiveProbeSettings are the absolute folders and the time limit of the live probe service.
type LiveProbeSettings struct {
	ForgeDirectory, ProjectDirectory string        // absolute
	Timeout                          time.Duration // LiveProbeTimeout in production
}

// LiveProbeNodeReport is one node line of the report.
type LiveProbeNodeReport struct {
	NodeID              string `json:"node_id"`
	Connector           string `json:"connector"`
	Operation           string `json:"operation"`
	Status              string `json:"status"`
	ErrorCode           string `json:"error_code"`
	HTTPStatus          int    `json:"http_status"`
	LatencyMilliseconds int64  `json:"latency_ms"`
}

// DeployService installs the workflow in the local scheduler and runs it (S51).
type DeployService interface {
	// Deploy installs one scheduler entry and saves a canary deployment (`forge deploy`).
	Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error)
	// Undeploy removes the scheduler entry and marks the deployment undeployed (`forge undeploy`).
	Undeploy(ctx context.Context) (*deploymodels.Deployment, error)
	// StartRun runs the workflow once; scheduled runs only when a fire time is due (`forge runs start`).
	StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error)
	// DecideRun approves or rejects a waiting run's approval and resumes the run (`forge approve` / `forge reject`).
	DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error)
}

// RestoringDeployService can also put back the version that ran before an update.
type RestoringDeployService interface {
	DeployService
	// RestoreDeployment deploys like Deploy, but with the framework and the Python of the version that ran before. It
	// looks for no other Python, installs nothing and asks nobody: a Python that cannot run the version is a warning,
	// never a reason to leave the workflow undeployed (D76).
	RestoreDeployment(ctx context.Context, request RestoreDeploymentRequest) (RestoredDeployment, error)
	// KeepDeployedPython returns the Python the deployed product uses now. A deployment from before the path was saved
	// gets it saved, when it can run the product; "" means that no Python can.
	KeepDeployedPython(ctx context.Context) (string, error)
	// DeployedProductWarning says why the next run of the deployed product would fail and the command that repairs it;
	// "" when it can run.
	DeployedProductWarning(ctx context.Context) string
}

// RestoreDeploymentRequest names the version that ran before, as its deployment record did.
type RestoreDeploymentRequest struct {
	Target     string
	Framework  string // "" means the record is not known; then the spec decides
	PythonPath string // the python it ran with; "" in a record from before it was saved
}

// RestoredDeployment is the version that is deployed again.
type RestoredDeployment struct {
	Deployment *deploymodels.Deployment
	Warning    string // why its next run would fail, and the command that repairs it; "" when it can run
}

// DeployDependencies are the services, repositories and adapters the deploy service uses.
type DeployDependencies struct {
	PhaseService         PhaseService
	IntentService        IntentService
	SpecService          SpecService
	ApprovalService      ApprovalService
	DeploymentRepository DeploymentRepository
	RunRepository        RunRepository
	Deployer             Deployer
	NodeRunner           NodeRunner
	PythonRunner         NodeRunner // the same program runner, started with python (D1671)
	ProcessRunner        ProcessRunner
	RunLock              RunLock
	ProjectFileStore     FileStore     // to check src/main.ts
	SecretScanner        SecretScanner // S13
	LoginService         LoginService  // ADR 0008: a workflow that calls a model needs the user's key
	// SecretEnvFileService adds the filled .env values to a live run's environment (feature 006). nil: the run sees
	// Forge's own environment only.
	SecretEnvFileService SecretEnvFileService
	// FrameworkChangeService refuses a deploy or a run when config.json names another framework than the signed
	// contract; required: nil makes every use an error.
	FrameworkChangeService FrameworkChangeService
	// ProductEnvironmentChecker says whether a Python product can run, and with which Python; nil refuses every one.
	ProductEnvironmentChecker ProductEnvironmentChecker
	Logger                    *slog.Logger
	CurrentTime               func() time.Time
	RandomSource              io.Reader // crypto/rand.Reader in production; run ids use NewLiveRunID
}

// DeploySettings are the absolute folders and programs deploy writes into the scheduler entry.
type DeploySettings struct {
	ForgeDirectory, ProjectDirectory string // absolute
	ForgeExecutable                  string // absolute
	NodeCommand                      string // S34 NodeConfig value, resolved with LookPath at deploy
	PythonCommand                    string // FORGE_PYTHON_COMMAND; only for a deployment saved without a python path
	RunTimeout                       time.Duration
	MachineZone                      *time.Location // time.Local in production
	BaseEnvironment                  []string       // os.Environ() from config
}

// ProbeDeployService is S51's DeployService plus a Deploy that runs the live read probe first (D10).
type ProbeDeployService interface {
	DeployService
	// DeployWithProbe is `forge deploy --probe`: probe the live project, and deploy only when the probe passed.
	DeployWithProbe(ctx context.Context, target string) (*deploymodels.ProbedDeployment, error)
}

// RunnableProject is what a scheduled run starts: the framework picked in intake and the absolute programs.
type RunnableProject struct {
	Framework  string
	NodePath   string
	PythonPath string // "" unless the framework's export is a Python project
}
