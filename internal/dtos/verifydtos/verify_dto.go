package verifydtos

// VerifyReportDTO is what forge verify prints.
type VerifyReportDTO struct {
	Workflow               string             `json:"workflow"`
	SpecHash               string             `json:"spec_hash"`
	Verdict                string             `json:"verdict"`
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
