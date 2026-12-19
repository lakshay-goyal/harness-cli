package deploydtos

import "encoding/json"

// DeploymentDTO is what `forge deploy` and `forge undeploy` show about the deployment.
type DeploymentDTO struct {
	EntryID            string   `json:"entry_id"`
	Scheduler          string   `json:"scheduler"`
	Status             string   `json:"status"`
	Autonomy           string   `json:"autonomy"`
	Schedule           string   `json:"schedule"`
	TimeZone           string   `json:"time_zone"`
	ScheduleMode       string   `json:"schedule_mode"`
	InstalledSchedule  string   `json:"installed_schedule"`
	GoodCanaryRuns     int      `json:"good_canary_runs"`
	CanaryRunsRequired int      `json:"canary_runs_required"`
	RequiredSecrets    []string `json:"required_secrets"`  // names only
	DeployedAt         string   `json:"deployed_at"`       // RFC 3339 UTC
	LiveAt             string   `json:"live_at,omitempty"` // RFC 3339 UTC; "" while canary
}

// RunOutcomeDTO is what `forge runs start`, `forge approve` and `forge reject` show about the run.
type RunOutcomeDTO struct {
	RunID              string `json:"run_id"`
	Status             string `json:"status"`
	Trigger            string `json:"trigger"`
	FailedNode         string `json:"failed_node"`
	ErrorCode          string `json:"error_code"`
	Reason             string `json:"reason"`
	DeploymentStatus   string `json:"deployment_status"`
	Canary             bool   `json:"canary"`
	AutoApproved       int    `json:"auto_approved"`
	GoodCanaryRuns     int    `json:"good_canary_runs"`
	CanaryRunsRequired int    `json:"canary_runs_required"`
	Warning            string `json:"warning,omitempty"` // what did not work although the run could start
}

// RunListDTO is what `forge runs` shows: the latest state of each run, newest first.
type RunListDTO struct {
	Runs          []RunRowDTO       `json:"runs"`
	Notifications []NotificationDTO `json:"notifications,omitempty"` // only when some are unseen (S81)
}

// NotificationDTO is one failure notification as `forge runs` and `forge monitor` show it. It never carries run output.
type NotificationDTO struct {
	Key      string `json:"key"`
	Event    string `json:"event"`
	Channel  string `json:"channel"`
	Delivery string `json:"delivery"`
	RunID    string `json:"run_id,omitempty"`
	At       string `json:"at"` // RFC 3339 UTC
	Message  string `json:"message"`
}

// RunRowDTO is one run (or one index line in `forge logs`).
type RunRowDTO struct {
	RunID      string `json:"run_id"`
	Status     string `json:"status"`
	Trigger    string `json:"trigger"`
	StartedAt  string `json:"started_at"`  // RFC 3339 UTC
	FinishedAt string `json:"finished_at"` // RFC 3339 UTC; "" while running
	ErrorCode  string `json:"error_code"`
	Canary     bool   `json:"canary"`
	Reason     string `json:"reason,omitempty"` // why a refused run did not start; "" for every other status
}

// RunLogDTO is what `forge logs <run-id>` shows.
type RunLogDTO struct {
	RunID    string      `json:"run_id"`
	Entries  []RunRowDTO `json:"entries"`
	Version  string      `json:"version"`
	SpecHash string      `json:"spec_hash"`
	Mode     string      `json:"mode"`
	Spans    []SpanDTO   `json:"spans"`
	Output   string      `json:"output"`
}

// SpanDTO is one node of the run's trace. Output is redacted and only printed with --json.
type SpanDTO struct {
	NodeID     string          `json:"node_id"`
	Status     string          `json:"status"`
	ErrorCode  string          `json:"error_code"`
	LatencyMS  int64           `json:"latency_ms"`
	CostUSD    float64         `json:"cost_usd"`
	CostSource string          `json:"cost_source,omitempty"`
	Tokens     int             `json:"tokens,omitempty"`
	Output     json.RawMessage `json:"output,omitempty"`
}

// ApprovalListDTO is what `forge approvals` shows.
type ApprovalListDTO struct {
	Approvals []ApprovalRowDTO `json:"approvals"`
}

// ApprovalRowDTO is one pending approval. Payload is redacted.
type ApprovalRowDTO struct {
	RunID       string          `json:"run_id"`
	NodeID      string          `json:"node_id"`
	Channel     string          `json:"channel"`
	Summary     string          `json:"summary"`
	RequestedAt string          `json:"requested_at"` // RFC 3339 UTC
	TimeoutAt   string          `json:"timeout_at"`   // RFC 3339 UTC
	Payload     json.RawMessage `json:"payload"`
	Expired     bool            `json:"expired"`
}
