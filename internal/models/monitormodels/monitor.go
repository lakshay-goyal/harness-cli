package monitormodels

import "time"

// Monitor check names, in report order.
const (
	MonitorCheckSuccessRate = "success_rate"
	MonitorCheckLatency     = "latency"
	MonitorCheckLLMCost     = "llm_cost"
	MonitorCheckJudgeDrift  = "judge_drift"
	MonitorCheckAuth        = "auth"
)

// Monitor check statuses. Only "tripped" changes the exit code and writes an alert.
const (
	MonitorStatusOK      = "ok"
	MonitorStatusWarn    = "warn"
	MonitorStatusTripped = "tripped"
	MonitorStatusUnknown = "unknown"
)

// MonitorReport is the result of one CheckMonitors call (not stored).
type MonitorReport struct {
	SpecHash              string         `json:"spec_hash"`
	DeploymentStatus      string         `json:"deployment_status"`
	CheckedAt             time.Time      `json:"checked_at"`
	RunsSinceDeploy       int            `json:"runs_since_deploy"`
	Checks                []MonitorCheck `json:"checks"`
	NewRegressionFixtures []string       `json:"new_regression_fixtures"` // FORGE_DIR-relative paths
	AlertsWritten         int            `json:"alerts_written"`
	Notes                 []string       `json:"notes"`
}

// MonitorCheck is one monitor's result. Value and Threshold are display text.
type MonitorCheck struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	Value     string `json:"value"`
	Threshold string `json:"threshold"`
	Message   string `json:"message"`
	Source    string `json:"source"` // where the threshold comes from, e.g. "intent.budget.llm_usd_per_month"
}

// CurrentRegressionFixtureSchemaVersion is the regressions/<run-id>.json format.
const CurrentRegressionFixtureSchemaVersion = 1

// RegressionFixture is the stored evidence of one failed production run. It is written once and never rewritten.
type RegressionFixture struct {
	SchemaVersion int              `json:"schema_version"`
	RunID         string           `json:"run_id"`
	SpecHash      string           `json:"spec_hash"`
	Version       string           `json:"version,omitempty"`
	FailedNode    string           `json:"failed_node,omitempty"`
	ErrorCode     string           `json:"error_code,omitempty"`
	Reason        string           `json:"reason,omitempty"`
	StartedAt     time.Time        `json:"started_at"`
	FinishedAt    *time.Time       `json:"finished_at,omitempty"`
	CapturedAt    time.Time        `json:"captured_at"`
	Spans         []RegressionSpan `json:"spans"`
}

// RegressionSpan is one trace span of the failed run. OutputText is redacted and at most 16 KiB.
type RegressionSpan struct {
	NodeID     string `json:"node_id"`
	Status     string `json:"status"`
	ErrorCode  string `json:"error_code,omitempty"`
	LatencyMS  int64  `json:"latency_ms"`
	OutputText string `json:"output_text"`
}
