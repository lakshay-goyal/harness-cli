package verifydtos

// VerifyReportDTO is what forge verify prints.
type VerifyReportDTO struct {
	Verdict                string             `json:"verdict"`
	Workflow               string             `json:"workflow"`
	SpecHash               string             `json:"spec_hash"`
	Layers                 []VerifyLayerDTO   `json:"layers"`   // ladder order, only the layers in the report
	Problems               []VerifyProblemDTO `json:"problems"` // at most 50, layer order
	Notes                  []string           `json:"notes"`    // every layer's notes, layer order
	JudgeFellBack          bool               `json:"judge_fell_back"`
	BuildUSD               float64            `json:"build_usd"`
	BuildUnknownCostTokens int                `json:"build_unknown_cost_tokens,omitempty"`
	LegacyBuildUSD         float64            `json:"legacy_build_usd,omitempty"`
	HasUnknownCost         bool               `json:"has_unknown_cost,omitempty"` // some run has an unknown cost, even with 0 counted tokens
	CostIsEstimate         bool               `json:"cost_is_estimate,omitempty"` // some part of build_usd comes from a price list
	ProjectedRunUSDMonth   float64            `json:"projected_run_usd_month"`
	ReportPath             string             `json:"report_path"`
	HTMLReportPath         string             `json:"html_report_path,omitempty"`
	GateRecorded           bool               `json:"gate_recorded"`
}

// VerifyToolDTO is what the agent's run_verify tool returns: why the repair loop stopped, when it did, and then the
// report. The order matters, because a long tool result is cut at the end. Every path starts with ".forge/".
type VerifyToolDTO struct {
	Blocked          *BlockedReportDTO `json:"blocked,omitempty"`
	*VerifyReportDTO                   // nil, and left out of the JSON, when no report was saved
}

// BlockedReportDTO says why the repair loop gave up and what it tried.
type BlockedReportDTO struct {
	StopReason string          `json:"stop_reason"`
	Reason     string          `json:"reason"` // one plain sentence
	NodeID     string          `json:"node_id,omitempty"`
	Layer      string          `json:"layer"`
	Assertion  string          `json:"assertion,omitempty"`
	Message    string          `json:"message,omitempty"`
	TriesUsed  int             `json:"tries_used"`
	MaxTries   int             `json:"max_tries"`
	Attempts   []FixAttemptDTO `json:"attempts"`
	ReportPath string          `json:"report_path"` // the saved blocked report
}

// FixAttemptDTO is one try of the repair loop.
type FixAttemptDTO struct {
	Number    int      `json:"number"` // counting from 1
	NodeID    string   `json:"node_id"`
	Layer     string   `json:"layer"`
	Assertion string   `json:"assertion"`
	Outcome   string   `json:"outcome"`
	Problem   string   `json:"problem,omitempty"`
	Files     []string `json:"files"` // project files this try wrote
}

// VerifyLayerDTO is one layer row of the verify output.
type VerifyLayerDTO struct {
	Layer     string `json:"layer"`
	Status    string `json:"status"`
	Mandatory bool   `json:"mandatory"`
	Summary   string `json:"summary"` // "14 rules", "5/6 nodes pass", "skipped" …
}

// VerifyProblemDTO is one failure, or one node, edge or criterion that did not pass.
type VerifyProblemDTO struct {
	Layer     string `json:"layer"`
	Subject   string `json:"subject"` // node id, "<from>-><to>" or criterion id
	Assertion string `json:"assertion"`
	Message   string `json:"message"`
}
