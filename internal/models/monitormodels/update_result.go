package monitormodels

import (
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
)

// CurrentUpdateRecordSchemaVersion is the format of updates/current/update.json.
const CurrentUpdateRecordSchemaVersion = 1

// Update statuses.
const (
	UpdateStatusPreparing      = "preparing"
	UpdateStatusProposing      = "proposing"
	UpdateStatusPlanning       = "planning"
	UpdateStatusBuilding       = "building"
	UpdateStatusVerifying      = "verifying"
	UpdateStatusShadowing      = "shadowing"
	UpdateStatusAccepting      = "accepting"
	UpdateStatusInstalling     = "installing"
	UpdateStatusCanary         = "canary"
	UpdateStatusPromoted       = "promoted"
	UpdateStatusRolledBack     = "rolled_back"
	UpdateStatusAborted        = "aborted"
	UpdateStatusFailed         = "failed"
	UpdateStatusRecoveryFailed = "recovery_failed"
	UpdateStatusReinstalled    = "reinstalled" // --reinstall finished
	UpdateStatusUpToDate       = "up_to_date"  // --reinstall had nothing to do (never saved)
	UpdateStatusRepaired       = "repaired"    // --reinstall installed the deployed version's Python packages again (never saved)
)

// Update modes.
const (
	UpdateModeChange    = "change"    // forge update "<change>"
	UpdateModeReinstall = "reinstall" // forge update --reinstall
)

// Rollback causes.
const (
	UpdateCauseMonitorTrip      = "monitor_trip"
	UpdateCausePromotionRefused = "promotion_refused"
	UpdateCauseUser             = "user"
)

// UpdateWorkspace is one copy of the live folders. Directories are FORGE_DIR-relative.
type UpdateWorkspace struct {
	Name             string   `json:"name"`              // baseline | candidate
	ForgeDirectory   string   `json:"forge_directory"`   // updates/current/candidate/project/.forge
	ProjectDirectory string   `json:"project_directory"` // updates/current/candidate/project
	Files            []string `json:"files"`             // every file written, FORGE_DIR-relative, sorted
	// NodeIDs are the nodes whose per-node folders the workspace may hold, so deleting the workspace also deletes
	// what the build generated for them.
	NodeIDs []string `json:"node_ids,omitempty"`
}

// UpdateTrigger is what asked for the update.
type UpdateTrigger struct {
	Kind   string `json:"kind"`             // user_request | monitor_alert | research_expiry
	Detail string `json:"detail,omitempty"` // one line, at most 500 characters
}

// ShadowDifference is one ledger key whose count differs between baseline and candidate.
type ShadowDifference struct {
	At             time.Time `json:"at"`
	NodeID         string    `json:"node_id"`
	Connector      string    `json:"connector"`
	Operation      string    `json:"operation"`
	BaselineCount  int       `json:"baseline_count"`
	CandidateCount int       `json:"candidate_count"`
	Expected       bool      `json:"expected"`
}

// ShadowComparison is the result of one shadow run.
type ShadowComparison struct {
	BaselineRunID         string             `json:"baseline_run_id"`
	CandidateRunID        string             `json:"candidate_run_id"`
	BaselineStatus        string             `json:"baseline_status"` // S21 CheckStatus text
	CandidateStatus       string             `json:"candidate_status"`
	BaselineEffects       int                `json:"baseline_effects"`
	CandidateEffects      int                `json:"candidate_effects"`
	ExpectedDifferences   int                `json:"expected_differences"`
	UnexpectedDifferences int                `json:"unexpected_differences"`
	Differences           []ShadowDifference `json:"differences"` // at most 50, sorted by time, node, connector, operation
	Passed                bool               `json:"passed"`
}

// UpdateRecord is updates/current/update.json (and updates/history/<id>.json when finished).
type UpdateRecord struct {
	SchemaVersion              int                        `json:"schema_version"`
	UpdateID                   string                     `json:"update_id"`
	Status                     string                     `json:"status"`
	Mode                       string                     `json:"mode"` // change | reinstall
	Change                     string                     `json:"change"`
	Trigger                    UpdateTrigger              `json:"trigger"`
	ChangedClaims              []string                   `json:"changed_claims,omitempty"`
	LiveVersion                string                     `json:"live_version"`
	LiveSpecHash               string                     `json:"live_spec_hash"`
	DeployTarget               string                     `json:"deploy_target"`
	LiveFramework              string                     `json:"live_framework,omitempty"`   // of deployment.json when the update started; a restore deploys it again
	LivePythonPath             string                     `json:"live_python_path,omitempty"` // the same for the python of a Python product
	CandidateSpecHash          string                     `json:"candidate_spec_hash,omitempty"`
	CandidateVersion           string                     `json:"candidate_version,omitempty"`
	Plan                       *designmodels.ReverifyPlan `json:"plan,omitempty"` // S52, after the forge.lock and regression nodes are added
	ScopedNodeIDs              []string                   `json:"scoped_node_ids,omitempty"`
	ReportPath                 string                     `json:"report_path,omitempty"` // candidate FORGE_DIR-relative report path
	RegressionsRun             int                        `json:"regressions_run"`
	RegressionsPassed          int                        `json:"regressions_passed"`
	FailedRegressionRunIDs     []string                   `json:"failed_regression_run_ids,omitempty"`
	Shadow                     *ShadowComparison          `json:"shadow,omitempty"`
	CanaryRunsRequired         int                        `json:"canary_runs_required,omitempty"`
	ArchitectCostUSD           float64                    `json:"architect_cost_usd"`
	ArchitectUnknownCostTokens int                        `json:"architect_unknown_cost_tokens,omitempty"` // tokens without a known price
	sharedmodels.CostQuality                              // of ArchitectCostUSD
	SchemaNote                 string                     `json:"schema_note,omitempty"` // which schema names Forge corrected; "" for none
	Warnings                   []string                   `json:"warnings,omitempty"`    // lint warnings of the proposal, one line each
	Baseline                   UpdateWorkspace            `json:"baseline"`
	Candidate                  UpdateWorkspace            `json:"candidate"`
	Cause                      string                     `json:"cause,omitempty"`
	Reasons                    []string                   `json:"reasons,omitempty"`
	ErrorCode                  string                     `json:"error_code,omitempty"`
	StartedAt                  time.Time                  `json:"started_at"`
	UpdatedAt                  time.Time                  `json:"updated_at"`
	FinishedAt                 *time.Time                 `json:"finished_at,omitempty"`
}

// UpdateResult is what UpdateService returns to the command (never saved).
type UpdateResult struct {
	UpdateID           string
	Status             string
	LiveVersion        string
	CandidateVersion   string // "" before install
	Bump               string
	ChangedNodeIDs     []string // plan findings' node ids, spec order
	ScopedNodeIDs      []string
	ReportPath         string
	Shadow             *ShadowComparison
	CanaryRunsRequired int
	GoodCanaryRuns     int
	Cause              string
	Reasons            []string
	Warning            string   // the restored version cannot run yet, why, and the command that repairs it; "" when it can
	SchemaNote         string   // which schema names Forge corrected; "" for none
	Warnings           []string // lint warnings of the proposal, one line each
}
