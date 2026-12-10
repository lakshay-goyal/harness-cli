package deploymodels

import "time"

// CurrentLiveProbeSchemaVersion is the format of probes/<run-id>.json.
const CurrentLiveProbeSchemaVersion = 1

// Who asked for a live read probe.
const (
	LiveProbeTriggerManual = "manual" // forge probe
	LiveProbeTriggerDeploy = "deploy" // forge deploy --probe
	LiveProbeTriggerUpdate = "update" // forge update, plan lists live_read_probe
)

// Probe outcomes (whole probe) and node outcomes.
const (
	LiveProbeStatusPassed      = "passed"
	LiveProbeStatusFailed      = "failed"
	LiveProbeStatusIncomplete  = "incomplete"
	LiveProbeStatusNoReadNodes = "no_read_nodes"

	LiveProbeNodeOK           = "ok"
	LiveProbeNodeAuthFailed   = "auth_failed"
	LiveProbeNodeScopeMissing = "scope_missing"
	LiveProbeNodeError        = "error"
	LiveProbeNodeSkipped      = "skipped"
	LiveProbeNodeWriteRefused = "write_refused"
)

// UpdateStatusProbing is the S63 update status while the live read probe runs (D14).
const UpdateStatusProbing = "probing"

// LiveProbeRecord is one saved live read probe. It holds names and outcomes, never values.
type LiveProbeRecord struct {
	SchemaVersion    int                   `json:"schema_version"`
	RunID            string                `json:"run_id"`
	Trigger          string                `json:"trigger"`
	TriggerDetail    string                `json:"trigger_detail,omitempty"` // the update id for trigger "update"
	ProjectDirectory string                `json:"project_directory"`        // "." for live, FORGE_DIR-relative workspace otherwise
	SpecHash         string                `json:"spec_hash"`
	Version          string                `json:"version"` // compiled "spec-<12 hex>"
	Status           string                `json:"status"`
	Nodes            []LiveProbeNodeResult `json:"nodes"`
	StartedAt        time.Time             `json:"started_at"`
	FinishedAt       time.Time             `json:"finished_at"`
}

// LiveProbeNodeResult is the outcome of one read node.
type LiveProbeNodeResult struct {
	NodeID              string `json:"node_id"`
	Connector           string `json:"connector"`
	Operation           string `json:"operation"`
	Status              string `json:"status"`
	ErrorCode           string `json:"error_code,omitempty"`
	HTTPStatus          int    `json:"http_status,omitempty"`
	LatencyMilliseconds int64  `json:"latency_ms"`
}

// LiveProbeTarget says what ProbeWorkspace probes (used by the update flow).
type LiveProbeTarget struct {
	Trigger                   string
	TriggerDetail             string
	WorkspaceProjectDirectory string   // FORGE_DIR-relative, e.g. updates/current/candidate/project
	NodeIDs                   []string // read nodes only; the caller filters (R28)
	SecretNames               []string
}

// ProbedDeployment is what DeployWithProbe returns.
type ProbedDeployment struct {
	Probe      *LiveProbeRecord
	Deployment *Deployment // nil when the probe did not pass or Deploy failed
}
