package monitormodels

import "time"

// NorthStarKeepDays is the number of days a deployed workflow must still run to count as kept (PRD §1).
const NorthStarKeepDays = 14

// Workflow statuses.
const (
	NorthStarStatusKept        = "kept"
	NorthStarStatusNotKept     = "not_kept"
	NorthStarStatusTooYoung    = "too_young"
	NorthStarStatusNotDeployed = "not_deployed"
)

// Check statuses.
const (
	NorthStarCheckPass    = "pass"
	NorthStarCheckFail    = "fail"
	NorthStarCheckUnknown = "unknown"
)

// Check names, in the order they are reported.
const (
	NorthStarCheckVerified            = "verified"
	NorthStarCheckDeployedSpecMatches = "deployed_spec_matches"
	NorthStarCheckDeploymentLive      = "deployment_live"
	NorthStarCheckStillRunning        = "still_running"
	NorthStarCheckOutputsAccepted     = "outputs_accepted"
)

// NorthStarCheck is the result of one condition.
type NorthStarCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// NorthStarWorkflow is the result for one project folder.
type NorthStarWorkflow struct {
	Directory  string           `json:"directory"`
	Name       string           `json:"name"`
	Status     string           `json:"status"`
	DeployedAt *time.Time       `json:"deployed_at,omitempty"`
	AgeDays    int              `json:"age_days"`
	EligibleAt *time.Time       `json:"eligible_at,omitempty"` // set for too_young
	Checks     []NorthStarCheck `json:"checks,omitempty"`      // five checks when eligible, none otherwise
	Reasons    []string         `json:"reasons"`               // one line per check that is not pass, or the reason for too_young / not_deployed
}

// NorthStarResult is one measurement.
type NorthStarResult struct {
	MeasuredAt  time.Time           `json:"measured_at"`
	KeepDays    int                 `json:"keep_days"`
	Generated   int                 `json:"generated"` // every measured folder
	Eligible    int                 `json:"eligible"`  // kept + not_kept
	Kept        int                 `json:"kept"`
	TooYoung    int                 `json:"too_young"`
	NotDeployed int                 `json:"not_deployed"`
	Rate        *float64            `json:"rate"`      // nil when Eligible is 0
	Workflows   []NorthStarWorkflow `json:"workflows"` // argument order
}
