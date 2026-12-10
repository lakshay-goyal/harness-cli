package deploydtos

// LiveProbeDTO is what `forge probe` and `forge deploy --probe` show about one live read probe.
type LiveProbeDTO struct {
	RunID      string             `json:"run_id"`
	Trigger    string             `json:"trigger"`
	Status     string             `json:"status"`
	SpecHash   string             `json:"spec_hash"`
	Nodes      []LiveProbeNodeDTO `json:"nodes"`
	RecordPath string             `json:"record_path"` // FORGE_DIR-relative
	StartedAt  string             `json:"started_at"`  // RFC 3339 UTC
	FinishedAt string             `json:"finished_at"`
}

// LiveProbeNodeDTO is the outcome of one read node.
type LiveProbeNodeDTO struct {
	NodeID     string `json:"node_id"`
	Connector  string `json:"connector"`
	Operation  string `json:"operation"`
	Status     string `json:"status"`
	ErrorCode  string `json:"error_code,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
	LatencyMS  int64  `json:"latency_ms"`
}

// ProbedDeploymentDTO is what `forge deploy --probe --json` prints: the probe, then the deployment or null.
type ProbedDeploymentDTO struct {
	Probe      LiveProbeDTO   `json:"probe"`
	Deployment *DeploymentDTO `json:"deployment"` // S51 DTO; null when not deployed
}
